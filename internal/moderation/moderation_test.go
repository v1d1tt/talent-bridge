package moderation_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/v1d1tt/talent-bridge/internal/auth"
	"github.com/v1d1tt/talent-bridge/internal/auth/authtest"
	"github.com/v1d1tt/talent-bridge/internal/auth/fakegoogle"
	"github.com/v1d1tt/talent-bridge/internal/moderation"
	"github.com/v1d1tt/talent-bridge/internal/profile"
	"github.com/v1d1tt/talent-bridge/internal/scouting"
	"github.com/v1d1tt/talent-bridge/internal/server"
	"github.com/v1d1tt/talent-bridge/internal/store"
)

type upProbe struct{}

func (upProbe) Probe(context.Context) (int64, error) { return 1, nil }

// world is the app with a database, the fake Google, the scouting service
// and the moderation service.
type world struct {
	*authtest.Env
}

func newWorld(t *testing.T, limits moderation.Limits, opts ...func(*moderation.Service)) *world {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	w := &world{}
	var once sync.Once
	var app http.Handler
	w.Env = authtest.New(t, func(s *auth.Service) http.Handler {
		return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			once.Do(func() {
				profiles := profile.New(w.DB, nil)
				sc := scouting.New(w.DB, profiles, scouting.Limits{PerDay: 1000, MaxPending: 1000})
				mod := moderation.New(w.DB, profiles, limits)
				for _, o := range opts {
					o(mod)
				}
				app = server.New(server.Config{StaticDir: dir, Probe: upProbe{}, Version: "test", Auth: s,
					Profiles: profiles, Scouting: sc, Moderation: mod})
			})
			app.ServeHTTP(rw, r)
		})
	})
	return w
}

// person is a signed-in user.
type person struct {
	c        *http.Client
	id, csrf string
	identity fakegoogle.Identity
}

func (w *world) as(t *testing.T, role auth.Role) person {
	t.Helper()
	c := w.Client(t)
	id := authtest.NewIdentity()
	if role == auth.RoleAdmin {
		id.Sub, id.Email = "sub-admin-"+rand.Text(), authtest.AdminEmail
	}
	w.SignIn(t, c, id)
	me := w.Me(t, c)
	if role == auth.RoleAthlete || role == auth.RoleCoach {
		code, body := w.call(t, person{c: c, csrf: me.CSRFToken}, http.MethodPost, "/api/me/role", `{"role":"`+string(role)+`"}`)
		if code != http.StatusOK {
			t.Fatalf("choose role = %d %s", code, body)
		}
	}
	return person{c, me.User.ID, me.CSRFToken, id}
}

// call sends a request and returns the status and the raw body.
func (w *world) call(t *testing.T, p person, method, path, body string) (int, string) {
	t.Helper()
	res := w.Do(t, p.c, method, path, body, p.csrf)
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func uuid(t *testing.T, s string) pgtype.UUID {
	t.Helper()
	var u pgtype.UUID
	if err := u.Scan(s); err != nil {
		t.Fatal(err)
	}
	return u
}

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// findable gives a signed-in athlete a discoverable profile (18-22, so no
// guardian consent is needed).
func (w *world) findable(t *testing.T, a person) {
	t.Helper()
	ctx := context.Background()
	q := w.DB.Queries
	must(t, q.UpsertProfile(ctx, store.UpsertProfileParams{
		UserID: uuid(t, a.id), DisplayName: "Athlete " + a.id[:6], Bio: "Bowls fast.",
		AgeBand: text("18_22"), Region: text("delhi"), ContactPhone: text("+919876543210"),
	}))
	must(t, q.SetDiscoverable(ctx, store.SetDiscoverableParams{UserID: uuid(t, a.id), Discoverable: true}))
}

// request has the coach send a contact request to the athlete; it returns the id.
func (w *world) request(t *testing.T, coach, athlete person) string {
	t.Helper()
	code, body := w.call(t, coach, http.MethodPost, "/api/contact-requests",
		`{"athlete_id":"`+athlete.id+`","message":"Trial on Sunday?","email":"coach@example.com"}`)
	if code != http.StatusCreated {
		t.Fatalf("send request = %d %s", code, body)
	}
	var v struct{ ID string }
	must(t, json.Unmarshal([]byte(body), &v))
	return v.ID
}

func reportBody(target, id, reason, details string) string {
	b, _ := json.Marshal(map[string]string{"target": target, "id": id, "reason": reason, "details": details})
	return string(b)
}

// report sends a report and returns the status, the body and the new id.
func (w *world) report(t *testing.T, p person, target, id, reason, details string) (int, string, string) {
	t.Helper()
	code, body := w.call(t, p, http.MethodPost, "/api/reports", reportBody(target, id, reason, details))
	var v struct{ ID string }
	_ = json.Unmarshal([]byte(body), &v)
	return code, body, v.ID
}

func (w *world) mustReport(t *testing.T, p person, target, id string) string {
	t.Helper()
	code, body, rid := w.report(t, p, target, id, "spam", "")
	if code != http.StatusCreated {
		t.Fatalf("report %s %s = %d %s", target, id, code, body)
	}
	return rid
}

// queueRow is the part of an open report the tests read.
type queueRow struct {
	ID         string `json:"id"`
	TargetType string `json:"target_type"`
	Reason     string `json:"reason"`
	Details    string `json:"details"`
	Reporter   struct {
		ID string `json:"id"`
	} `json:"reporter"`
	Subject struct {
		ID     string `json:"id"`
		Banned bool   `json:"banned"`
		Hidden bool   `json:"hidden"`
	} `json:"subject"`
	Request *struct {
		Message string `json:"message"`
	} `json:"request"`
	Profile *struct {
		DisplayName string `json:"display_name"`
	} `json:"profile"`
}

// queue reads every page of the admin's open reports. Other tests leave
// open reports in the shared database, so it fails on a report seen twice.
func (w *world) queue(t *testing.T, admin person) map[string]queueRow {
	t.Helper()
	out := map[string]queueRow{}
	path := "/api/admin/reports"
	for range 10_000 {
		code, body := w.call(t, admin, http.MethodGet, path, "")
		if code != http.StatusOK {
			t.Fatalf("GET %s = %d %s", path, code, body)
		}
		var v struct {
			Reports []queueRow `json:"reports"`
			Open    int        `json:"open"`
			Next    *string    `json:"next"`
		}
		must(t, json.Unmarshal([]byte(body), &v))
		if v.Open < len(v.Reports) {
			t.Errorf("open = %d, but %d reports listed", v.Open, len(v.Reports))
		}
		for _, r := range v.Reports {
			if _, ok := out[r.ID]; ok {
				t.Fatalf("report %s is on two pages", r.ID)
			}
			out[r.ID] = r
		}
		if v.Next == nil {
			return out
		}
		path = "/api/admin/reports?after=" + *v.Next
	}
	t.Fatal("the queue never ended")
	return nil
}

func (w *world) act(t *testing.T, admin person, reportID, action string) (int, string) {
	t.Helper()
	return w.call(t, admin, http.MethodPost, "/api/admin/reports/"+reportID+"/"+action, "")
}

func (w *world) mustAct(t *testing.T, admin person, reportID, action string) {
	t.Helper()
	if code, body := w.act(t, admin, reportID, action); code != http.StatusOK {
		t.Fatalf("%s report %s = %d %s", action, reportID, code, body)
	}
}

// inScoutingList reads every page of the list and reports whether the athlete is on one.
func (w *world) inScoutingList(t *testing.T, coach person, athleteID string) bool {
	t.Helper()
	q := url.Values{"region": {"delhi"}, "age_band": {"18_22"}, "limit": {"50"}}
	for range 10_000 {
		code, body := w.call(t, coach, http.MethodGet, "/api/scouting?"+q.Encode(), "")
		if code != http.StatusOK {
			t.Fatalf("GET /api/scouting = %d %s", code, body)
		}
		var page struct {
			Athletes []struct {
				Athlete struct {
					AthleteID string `json:"athlete_id"`
				} `json:"athlete"`
			} `json:"athletes"`
			Next *string `json:"next"`
		}
		must(t, json.Unmarshal([]byte(body), &page))
		for _, r := range page.Athletes {
			if r.Athlete.AthleteID == athleteID {
				return true
			}
		}
		if page.Next == nil {
			return false
		}
		q.Set("after", *page.Next)
	}
	t.Fatal("the list never ended")
	return false
}

// logRows are the audit log rows about one user, oldest first.
type logRow struct {
	admin, action, report string
}

func (w *world) logFor(t *testing.T, subject string) []logRow {
	t.Helper()
	rows, err := w.conn(t).Query(context.Background(),
		`SELECT admin_id::text, action::text, coalesce(report_id::text, '') FROM moderation_log WHERE subject_id = $1 ORDER BY id`, subject)
	must(t, err)
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (logRow, error) {
		var l logRow
		err := r.Scan(&l.admin, &l.action, &l.report)
		return l, err
	})
	must(t, err)
	return out
}

func (w *world) conn(t *testing.T) *pgx.Conn {
	t.Helper()
	ctx := context.Background()
	c, err := pgx.Connect(ctx, os.Getenv("TEST_DATABASE_URL"))
	must(t, err)
	t.Cleanup(func() { _ = c.Close(ctx) })
	return c
}

func (w *world) reportState(t *testing.T, id string) string {
	t.Helper()
	var s string
	must(t, w.conn(t).QueryRow(context.Background(), `SELECT state::text FROM reports WHERE id = $1`, id).Scan(&s))
	return s
}

// ---------------------------------------------------------------- reports

// Who may report what: a target the reporter cannot see answers 404, like
// one that does not exist.
func TestReportAccess(t *testing.T) {
	w := newWorld(t, moderation.DefaultLimits)
	coach := w.as(t, auth.RoleCoach)
	other := w.as(t, auth.RoleCoach)
	athlete := w.as(t, auth.RoleAthlete)
	w.findable(t, athlete)
	hidden := w.as(t, auth.RoleAthlete) // has a profile, not discoverable
	must(t, w.DB.Queries.UpsertProfile(context.Background(), store.UpsertProfileParams{UserID: uuid(t, hidden.id), DisplayName: "Not listed"}))
	reqID := w.request(t, coach, athlete)
	noRole := w.as(t, auth.RoleNone)

	for _, tc := range []struct {
		name         string
		who          person
		target, id   string
		want         int
		wantMessage  bool
		reason       string
		details      string
		wantEnvelope string
	}{
		{name: "coach reports a findable profile", who: coach, target: "profile", id: athlete.id, want: 201},
		{name: "another coach reports the same profile", who: other, target: "profile", id: athlete.id, want: 201},
		{name: "coach reports a profile not in the list", who: coach, target: "profile", id: hidden.id, want: 404},
		{name: "athlete reports another athlete's profile", who: hidden, target: "profile", id: athlete.id, want: 404},
		{name: "coach reports themself as a profile", who: coach, target: "profile", id: coach.id, want: 404},
		{name: "athlete reports the coach of a request", who: athlete, target: "coach", id: reqID, want: 201},
		{name: "athlete reports the request", who: athlete, target: "contact_request", id: reqID, want: 201},
		{name: "another athlete reports the request", who: hidden, target: "contact_request", id: reqID, want: 404},
		{name: "the coach reports their own request", who: coach, target: "contact_request", id: reqID, want: 404},
		{name: "the coach reports themself", who: coach, target: "coach", id: reqID, want: 404},
		{name: "no role yet", who: noRole, target: "profile", id: athlete.id, want: 404},
		{name: "unknown id", who: coach, target: "profile", id: "00000000-0000-0000-0000-000000000000", want: 404},
		{name: "not a uuid", who: coach, target: "profile", id: "x", want: 404},
		{name: "unknown target type", who: coach, target: "user", id: athlete.id, want: 422},
		{name: "unknown reason", who: other, target: "contact_request", id: reqID, reason: "boring", want: 422},
		{name: "details too long", who: other, target: "profile", id: athlete.id, details: strings.Repeat("x", 501), want: 422},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reason := tc.reason
			if reason == "" {
				reason = "harassment"
			}
			code, body, _ := w.report(t, tc.who, tc.target, tc.id, reason, tc.details)
			if code != tc.want {
				t.Errorf("= %d %s, want %d", code, body, tc.want)
			}
		})
	}

	t.Run("signed out", func(t *testing.T) {
		res := w.Do(t, w.Client(t), http.MethodPost, "/api/reports", reportBody("profile", athlete.id, "spam", ""), "")
		_ = res.Body.Close()
		if res.StatusCode != http.StatusUnauthorized {
			t.Errorf("= %d, want 401", res.StatusCode)
		}
	})
	t.Run("no CSRF token", func(t *testing.T) {
		res := w.Do(t, coach.c, http.MethodPost, "/api/reports", reportBody("profile", athlete.id, "spam", ""), "")
		_ = res.Body.Close()
		if res.StatusCode != http.StatusForbidden {
			t.Errorf("= %d, want 403", res.StatusCode)
		}
	})
}

// A coach who sent a request may still report the athlete after the
// admin hid the profile (it left the list, not the coach's sent list).
func TestCoachReportsTheAthleteOfARequestAfterAHide(t *testing.T) {
	w := newWorld(t, moderation.DefaultLimits)
	admin := w.as(t, auth.RoleAdmin)
	coach, other := w.as(t, auth.RoleCoach), w.as(t, auth.RoleCoach)
	athlete := w.as(t, auth.RoleAthlete)
	w.findable(t, athlete)
	w.request(t, coach, athlete)
	w.mustAct(t, admin, w.mustReport(t, other, "profile", athlete.id), "hide")

	if code, body, _ := w.report(t, coach, "profile", athlete.id, "spam", ""); code != http.StatusCreated {
		t.Errorf("coach with a request = %d %s, want 201", code, body)
	}
	third := w.as(t, auth.RoleCoach)
	if code, body, _ := w.report(t, third, "profile", athlete.id, "spam", ""); code != http.StatusNotFound {
		t.Errorf("coach without a request = %d %s, want 404", code, body)
	}
}

// One open report per reporter and target; once resolved, a new one is allowed.
func TestDuplicateOpenReportIsRefused(t *testing.T) {
	w := newWorld(t, moderation.DefaultLimits)
	admin := w.as(t, auth.RoleAdmin)
	coach := w.as(t, auth.RoleCoach)
	athlete := w.as(t, auth.RoleAthlete)
	w.findable(t, athlete)
	reqID := w.request(t, coach, athlete)

	first := w.mustReport(t, coach, "profile", athlete.id)
	code, body, _ := w.report(t, coach, "profile", athlete.id, "impersonation", "again")
	if code != http.StatusConflict || !strings.Contains(body, `"already_reported"`) {
		t.Errorf("second open report = %d %s, want 409 already_reported", code, body)
	}

	// The coach and the request are two targets: one report each.
	w.mustReport(t, athlete, "coach", reqID)
	w.mustReport(t, athlete, "contact_request", reqID)
	if code, body, _ := w.report(t, athlete, "coach", reqID, "spam", ""); code != http.StatusConflict {
		t.Errorf("second coach report = %d %s, want 409", code, body)
	}

	w.mustAct(t, admin, first, "dismiss")
	if code, body, _ := w.report(t, coach, "profile", athlete.id, "spam", ""); code != http.StatusCreated {
		t.Errorf("report after a dismiss = %d %s, want 201", code, body)
	}
}

// Each user may send DefaultLimits.PerDay reports in 24 hours.
func TestReportRateLimit(t *testing.T) {
	w := newWorld(t, moderation.Limits{PerDay: 3})
	coach := w.as(t, auth.RoleCoach)
	for i := range 4 {
		a := w.as(t, auth.RoleAthlete)
		w.findable(t, a)
		code, body, _ := w.report(t, coach, "profile", a.id, "spam", "")
		want := http.StatusCreated
		if i == 3 {
			want = http.StatusTooManyRequests
		}
		if code != want {
			t.Errorf("report %d = %d %s, want %d", i+1, code, body, want)
		}
	}
}

// Reports sent at once by one user cannot pass the limit together: the
// per-reporter lock makes them count one after the other.
func TestReportRateLimitHoldsUnderConcurrency(t *testing.T) {
	w := newWorld(t, moderation.Limits{PerDay: 2}, func(s *moderation.Service) {
		s.SetAfterCount(func() { time.Sleep(50 * time.Millisecond) })
	})
	coach := w.as(t, auth.RoleCoach)
	var athletes []person
	for range 6 {
		a := w.as(t, auth.RoleAthlete)
		w.findable(t, a)
		athletes = append(athletes, a)
	}
	codes := make([]int, len(athletes))
	var wg sync.WaitGroup
	for i, a := range athletes {
		wg.Go(func() { codes[i], _, _ = w.report(t, coach, "profile", a.id, "spam", "") })
	}
	wg.Wait()
	created := 0
	for _, c := range codes {
		if c == http.StatusCreated {
			created++
		}
	}
	if created != 2 {
		t.Errorf("created %d reports at once (codes %v), want 2", created, codes)
	}
}

// The reporter's words are stored and returned exactly, as text. The page
// renders them as text (web tests); the JSON escapes the markup.
func TestReportDetailsAreKeptAsPlainText(t *testing.T) {
	w := newWorld(t, moderation.DefaultLimits)
	admin := w.as(t, auth.RoleAdmin)
	coach := w.as(t, auth.RoleCoach)
	athlete := w.as(t, auth.RoleAthlete)
	w.findable(t, athlete)
	details := `<img src=x onerror="alert(1)"> fake name`
	code, body, id := w.report(t, coach, "profile", athlete.id, "impersonation", "  "+details+"  ")
	if code != http.StatusCreated {
		t.Fatalf("= %d %s", code, body)
	}
	got := w.queue(t, admin)[id]
	if got.Details != details {
		t.Errorf("details = %q, want %q (trimmed, otherwise unchanged)", got.Details, details)
	}
	_, raw := w.call(t, admin, http.MethodGet, "/api/admin/reports", "")
	if strings.Contains(raw, "<img") {
		t.Errorf("the queue JSON holds raw markup: %s", raw)
	}
	other := w.as(t, auth.RoleCoach)
	if code, body, _ := w.report(t, other, "profile", athlete.id, "spam", "bad \x07 bell"); code != http.StatusUnprocessableEntity || !strings.Contains(body, "bad_details") {
		t.Errorf("control character = %d %s, want 422 bad_details", code, body)
	}
}

// ---------------------------------------------------------------- the queue

// Every queue route is the admin's: other roles get 403, signed out 401,
// and an admin without the CSRF token cannot act.
func TestQueueRoutesAreAdminOnly(t *testing.T) {
	w := newWorld(t, moderation.DefaultLimits)
	coach := w.as(t, auth.RoleCoach)
	athlete := w.as(t, auth.RoleAthlete)
	w.findable(t, athlete)
	rid := w.mustReport(t, coach, "profile", athlete.id)

	routes := []struct{ method, path string }{
		{http.MethodGet, "/api/admin/reports"},
		{http.MethodGet, "/api/admin/moderation"},
		{http.MethodPost, "/api/admin/reports/" + rid + "/dismiss"},
		{http.MethodPost, "/api/admin/reports/" + rid + "/hide"},
		{http.MethodPost, "/api/admin/reports/" + rid + "/ban"},
		{http.MethodPost, "/api/admin/users/" + athlete.id + "/unhide"},
		{http.MethodPost, "/api/admin/users/" + athlete.id + "/unban"},
	}
	for _, rt := range routes {
		for _, who := range []struct {
			name string
			p    person
			want int
		}{
			{"coach", coach, 403},
			{"athlete", athlete, 403},
			{"signed out", person{c: w.Client(t)}, 401},
		} {
			if code, body := w.call(t, who.p, rt.method, rt.path, ""); code != who.want {
				t.Errorf("%s %s as %s = %d %s, want %d", rt.method, rt.path, who.name, code, body, who.want)
			}
		}
	}
	admin := w.as(t, auth.RoleAdmin)
	noCSRF := admin
	noCSRF.csrf = ""
	for _, rt := range routes[2:] {
		if code, _ := w.call(t, noCSRF, rt.method, rt.path, ""); code != http.StatusForbidden {
			t.Errorf("%s %s without CSRF = %d, want 403", rt.method, rt.path, code)
		}
	}
	if got := w.reportState(t, rid); got != "open" {
		t.Errorf("report state after refused calls = %s, want open", got)
	}
}

// The queue shows each report's context: the profile card, or the request.
func TestQueueShowsContext(t *testing.T) {
	w := newWorld(t, moderation.DefaultLimits)
	admin := w.as(t, auth.RoleAdmin)
	coach := w.as(t, auth.RoleCoach)
	athlete := w.as(t, auth.RoleAthlete)
	w.findable(t, athlete)
	reqID := w.request(t, coach, athlete)
	p := w.mustReport(t, coach, "profile", athlete.id)
	c := w.mustReport(t, athlete, "contact_request", reqID)

	q := w.queue(t, admin)
	if r := q[p]; r.TargetType != "profile" || r.Subject.ID != athlete.id || r.Reporter.ID != coach.id ||
		r.Profile == nil || r.Profile.DisplayName != "Athlete "+athlete.id[:6] {
		t.Errorf("profile report = %+v", r)
	}
	if r := q[c]; r.TargetType != "contact_request" || r.Subject.ID != coach.id ||
		r.Request == nil || r.Request.Message != "Trial on Sunday?" {
		t.Errorf("request report = %+v", r)
	}
}

func TestDismissResolvesOneReportAndIsLogged(t *testing.T) {
	w := newWorld(t, moderation.DefaultLimits)
	admin := w.as(t, auth.RoleAdmin)
	coach, other := w.as(t, auth.RoleCoach), w.as(t, auth.RoleCoach)
	athlete := w.as(t, auth.RoleAthlete)
	w.findable(t, athlete)
	a := w.mustReport(t, coach, "profile", athlete.id)
	b := w.mustReport(t, other, "profile", athlete.id)

	w.mustAct(t, admin, a, "dismiss")
	if got := w.reportState(t, a); got != "dismissed" {
		t.Errorf("state = %s, want dismissed", got)
	}
	if got := w.reportState(t, b); got != "open" {
		t.Errorf("the other report = %s, want open", got)
	}
	if code, _ := w.act(t, admin, a, "dismiss"); code != http.StatusNotFound {
		t.Errorf("dismiss again = %d, want 404", code)
	}
	if got := w.logFor(t, athlete.id); len(got) != 1 || got[0] != (logRow{admin.id, "dismiss", a}) {
		t.Errorf("log = %+v, want one dismiss by the admin", got)
	}
	if !w.inScoutingList(t, coach, athlete.id) {
		t.Error("a dismiss must not hide the profile")
	}
}

// Hide: the profile leaves the scouting list at once, new requests are
// refused, the athlete is told, and unhide brings it back.
func TestHiddenProfileLeavesTheScoutingListAtOnce(t *testing.T) {
	w := newWorld(t, moderation.DefaultLimits)
	admin := w.as(t, auth.RoleAdmin)
	coach, other := w.as(t, auth.RoleCoach), w.as(t, auth.RoleCoach)
	athlete := w.as(t, auth.RoleAthlete)
	w.findable(t, athlete)
	if !w.inScoutingList(t, coach, athlete.id) {
		t.Fatal("the athlete is not in the list before the hide")
	}
	a := w.mustReport(t, coach, "profile", athlete.id)
	b := w.mustReport(t, other, "profile", athlete.id)

	w.mustAct(t, admin, a, "hide")
	if w.inScoutingList(t, coach, athlete.id) {
		t.Error("the hidden athlete is still in the scouting list")
	}
	code, body := w.call(t, other, http.MethodPost, "/api/contact-requests",
		`{"athlete_id":"`+athlete.id+`","message":"Hi","email":"c@example.com"}`)
	if code != http.StatusNotFound {
		t.Errorf("request to a hidden athlete = %d %s, want 404", code, body)
	}
	for _, id := range []string{a, b} {
		if got := w.reportState(t, id); got != "actioned" {
			t.Errorf("report %s = %s, want actioned (every open profile report on the athlete)", id, got)
		}
	}
	_, own := w.call(t, athlete, http.MethodGet, "/api/profile", "")
	if !strings.Contains(own, `"hidden":true`) {
		t.Errorf("own profile does not say hidden: %s", own)
	}
	// Turning discoverable off and on again does not undo the hide.
	for _, on := range []string{"false", "true"} {
		if code, body := w.call(t, athlete, http.MethodPut, "/api/profile/discoverable", `{"discoverable":`+on+`}`); code != http.StatusOK {
			t.Fatalf("discoverable %s = %d %s", on, code, body)
		}
	}
	if w.inScoutingList(t, coach, athlete.id) {
		t.Error("discoverable off and on brought the hidden athlete back")
	}

	if code, body := w.call(t, admin, http.MethodPost, "/api/admin/users/"+athlete.id+"/unhide", ""); code != http.StatusOK {
		t.Fatalf("unhide = %d %s", code, body)
	}
	if !w.inScoutingList(t, coach, athlete.id) {
		t.Error("the athlete is not back in the list after unhide")
	}
	if code, _ := w.call(t, admin, http.MethodPost, "/api/admin/users/"+athlete.id+"/unhide", ""); code != http.StatusNotFound {
		t.Errorf("unhide a visible profile = %d, want 404", code)
	}
	got := w.logFor(t, athlete.id)
	want := []logRow{{admin.id, "hide", a}, {admin.id, "unhide", ""}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("log = %+v, want %+v", got, want)
	}
}

// Deleting a hidden profile and saving it again does not undo the hide.
func TestResavedProfileStaysHidden(t *testing.T) {
	w := newWorld(t, moderation.DefaultLimits)
	admin := w.as(t, auth.RoleAdmin)
	coach := w.as(t, auth.RoleCoach)
	athlete := w.as(t, auth.RoleAthlete)
	w.findable(t, athlete)
	w.mustAct(t, admin, w.mustReport(t, coach, "profile", athlete.id), "hide")

	if code, body := w.call(t, athlete, http.MethodDelete, "/api/profile", ""); code != http.StatusNoContent && code != http.StatusOK {
		t.Fatalf("delete profile = %d %s", code, body)
	}
	w.findable(t, athlete)
	if w.inScoutingList(t, coach, athlete.id) {
		t.Error("a deleted and re-saved profile came back into the list")
	}
}

func TestHideIsOnlyForProfileReports(t *testing.T) {
	w := newWorld(t, moderation.DefaultLimits)
	admin := w.as(t, auth.RoleAdmin)
	coach := w.as(t, auth.RoleCoach)
	athlete := w.as(t, auth.RoleAthlete)
	w.findable(t, athlete)
	rid := w.mustReport(t, athlete, "coach", w.request(t, coach, athlete))
	if code, body := w.act(t, admin, rid, "hide"); code != http.StatusUnprocessableEntity {
		t.Errorf("hide a coach report = %d %s, want 422", code, body)
	}
	if got := w.reportState(t, rid); got != "open" {
		t.Errorf("state = %s, want open", got)
	}
}

// Ban: the coach is signed out at once and cannot sign in again; their
// pending requests are withdrawn; unban lets them sign in again.
func TestBannedCoachIsSignedOutAndRefusedAtSignIn(t *testing.T) {
	w := newWorld(t, moderation.DefaultLimits)
	admin := w.as(t, auth.RoleAdmin)
	coach := w.as(t, auth.RoleCoach)
	athlete, second := w.as(t, auth.RoleAthlete), w.as(t, auth.RoleAthlete)
	w.findable(t, athlete)
	w.findable(t, second)
	reqID := w.request(t, coach, athlete)
	answered := w.request(t, coach, second)
	if code, body := w.call(t, second, http.MethodPost, "/api/contact-requests/"+answered+"/accept", ""); code != http.StatusOK {
		t.Fatalf("accept = %d %s", code, body)
	}
	// A second browser of the same coach.
	laptop := w.Client(t)
	w.SignIn(t, laptop, coach.identity)
	rid := w.mustReport(t, athlete, "coach", reqID)
	also := w.mustReport(t, athlete, "contact_request", reqID)

	w.mustAct(t, admin, rid, "ban")

	n, err := w.DB.Queries.CountUserAuthSessions(context.Background(), uuid(t, coach.id))
	must(t, err)
	if n != 0 {
		t.Errorf("auth sessions after the ban = %d, want 0", n)
	}
	for name, c := range map[string]*http.Client{"phone": coach.c, "laptop": laptop} {
		res := w.Do(t, c, http.MethodGet, "/api/contact-requests/sent", "", "")
		_ = res.Body.Close()
		if res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: a coach route after the ban = %d, want 401", name, res.StatusCode)
		}
	}
	if next := w.SignIn(t, w.Client(t), coach.identity); next != "/signin?error=banned" {
		t.Errorf("banned sign-in goes to %q, want /signin?error=banned", next)
	}
	var state, answeredState string
	must(t, w.conn(t).QueryRow(context.Background(), `SELECT state::text FROM contact_requests WHERE id = $1`, reqID).Scan(&state))
	must(t, w.conn(t).QueryRow(context.Background(), `SELECT state::text FROM contact_requests WHERE id = $1`, answered).Scan(&answeredState))
	if state != "withdrawn" || answeredState != "accepted" {
		t.Errorf("requests after the ban: pending -> %s (want withdrawn), accepted -> %s (want accepted)", state, answeredState)
	}
	for _, id := range []string{rid, also} {
		if got := w.reportState(t, id); got != "actioned" {
			t.Errorf("report %s = %s, want actioned", id, got)
		}
	}

	if code, body := w.call(t, admin, http.MethodPost, "/api/admin/users/"+coach.id+"/unban", ""); code != http.StatusOK {
		t.Fatalf("unban = %d %s", code, body)
	}
	again := w.Client(t)
	if next := w.SignIn(t, again, coach.identity); strings.Contains(next, "error") {
		t.Errorf("sign-in after unban goes to %q", next)
	}
	if me := w.Me(t, again); me.User.ID != coach.id {
		t.Errorf("signed in as %q after unban, want %q", me.User.ID, coach.id)
	}
	got := w.logFor(t, coach.id)
	want := []logRow{{admin.id, "ban", rid}, {admin.id, "unban", ""}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("log = %+v, want %+v", got, want)
	}
}

// A banned athlete leaves the list at once too, and is signed out.
func TestBannedAthleteLeavesTheListAndIsSignedOut(t *testing.T) {
	w := newWorld(t, moderation.DefaultLimits)
	admin := w.as(t, auth.RoleAdmin)
	coach := w.as(t, auth.RoleCoach)
	athlete := w.as(t, auth.RoleAthlete)
	w.findable(t, athlete)
	w.mustAct(t, admin, w.mustReport(t, coach, "profile", athlete.id), "ban")
	if w.inScoutingList(t, coach, athlete.id) {
		t.Error("a banned athlete is still in the scouting list")
	}
	res := w.Do(t, athlete.c, http.MethodGet, "/api/profile", "", "")
	_ = res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("athlete route after the ban = %d, want 401", res.StatusCode)
	}
}

// The admin can never be banned (the owner must not lock themself out).
func TestAdminCannotBeBanned(t *testing.T) {
	w := newWorld(t, moderation.DefaultLimits)
	admin := w.as(t, auth.RoleAdmin)
	athlete := w.as(t, auth.RoleAthlete)
	// A report about the admin, written straight in: no route lets anyone see the admin.
	var rid string
	must(t, w.conn(t).QueryRow(context.Background(),
		`INSERT INTO reports (reporter_id, target_type, target_id, subject_id, reason) VALUES ($1, 'coach', $2, $2, 'spam') RETURNING id::text`,
		athlete.id, admin.id).Scan(&rid))
	if code, body := w.act(t, admin, rid, "ban"); code != http.StatusConflict || !strings.Contains(body, "cannot_ban_admin") {
		t.Errorf("ban the admin = %d %s, want 409 cannot_ban_admin", code, body)
	}
	if got := w.logFor(t, admin.id); len(got) != 0 {
		t.Errorf("a refused ban was logged: %+v", got)
	}
	if code, _ := w.call(t, admin, http.MethodGet, "/api/admin/reports", ""); code != http.StatusOK {
		t.Errorf("the admin was signed out by a refused ban (%d)", code)
	}
}

// The audit log refuses every change: it is evidence.
func TestModerationLogIsAppendOnly(t *testing.T) {
	w := newWorld(t, moderation.DefaultLimits)
	admin := w.as(t, auth.RoleAdmin)
	coach := w.as(t, auth.RoleCoach)
	athlete := w.as(t, auth.RoleAthlete)
	w.findable(t, athlete)
	w.mustAct(t, admin, w.mustReport(t, coach, "profile", athlete.id), "dismiss")
	ctx := context.Background()
	if _, err := w.conn(t).Exec(ctx, `UPDATE moderation_log SET action = 'ban' WHERE subject_id = $1`, athlete.id); err == nil {
		t.Error("UPDATE of the log was allowed")
	}
	if _, err := w.conn(t).Exec(ctx, `DELETE FROM moderation_log WHERE subject_id = $1`, athlete.id); err == nil {
		t.Error("DELETE from the log was allowed")
	}
}

// The register lists hidden profiles, banned users and the newest actions.
func TestModerationRegister(t *testing.T) {
	w := newWorld(t, moderation.DefaultLimits)
	admin := w.as(t, auth.RoleAdmin)
	coach := w.as(t, auth.RoleCoach)
	athlete := w.as(t, auth.RoleAthlete)
	w.findable(t, athlete)
	reqID := w.request(t, w.as(t, auth.RoleCoach), athlete)
	w.mustAct(t, admin, w.mustReport(t, coach, "profile", athlete.id), "hide")
	w.mustAct(t, admin, w.mustReport(t, athlete, "coach", reqID), "dismiss")
	other := w.as(t, auth.RoleAthlete)
	w.findable(t, other)
	w.mustAct(t, admin, w.mustReport(t, coach, "profile", other.id), "ban")

	code, body := w.call(t, admin, http.MethodGet, "/api/admin/moderation", "")
	if code != http.StatusOK {
		t.Fatalf("= %d %s", code, body)
	}
	var v struct {
		Hidden []struct{ ID string } `json:"hidden"`
		Banned []struct{ ID string } `json:"banned"`
		Log    []struct {
			Action  string `json:"action"`
			Subject struct {
				ID string `json:"id"`
			} `json:"subject"`
			Admin struct {
				ID string `json:"id"`
			} `json:"admin"`
		} `json:"log"`
	}
	must(t, json.Unmarshal([]byte(body), &v))
	has := func(list []struct{ ID string }, id string) bool {
		for _, x := range list {
			if x.ID == id {
				return true
			}
		}
		return false
	}
	if !has(v.Hidden, athlete.id) || has(v.Hidden, other.id) {
		t.Errorf("hidden = %+v", v.Hidden)
	}
	if !has(v.Banned, other.id) || has(v.Banned, athlete.id) {
		t.Errorf("banned = %+v", v.Banned)
	}
	if len(v.Log) == 0 || v.Log[0].Action != "ban" || v.Log[0].Subject.ID != other.id || v.Log[0].Admin.ID != admin.id {
		t.Errorf("newest log row = %+v, want the ban of %s", v.Log[:min(1, len(v.Log))], other.id)
	}
}

// State-machine pass (gap G2): a resolved report never changes again, in
// the database too. The reports_guard trigger (migration 00012) refuses a
// move back to open, a second resolution and any edit of what was
// reported; it allows the foreign-key SET NULL of request_id and
// resolved_by.
func TestDatabaseGuardsTheReportStates(t *testing.T) {
	w := newWorld(t, moderation.DefaultLimits)
	admin := w.as(t, auth.RoleAdmin)
	coach := w.as(t, auth.RoleCoach)
	athlete := w.as(t, auth.RoleAthlete)
	w.findable(t, athlete)
	reqID := w.request(t, coach, athlete)
	rid := w.mustReport(t, athlete, "contact_request", reqID)
	ctx := context.Background()
	conn := w.conn(t)
	// What was reported is fixed from the start, even while the report is open.
	if _, err := conn.Exec(ctx, `UPDATE reports SET details = 'edited' WHERE id = $1`, rid); err == nil {
		t.Error("editing an open report's details worked; want the trigger to refuse it")
	}
	w.mustAct(t, admin, rid, "dismiss")
	for _, stmt := range []string{
		`UPDATE reports SET state = 'open', resolved_at = NULL, resolved_by = NULL WHERE id = $1`,
		`UPDATE reports SET state = 'actioned' WHERE id = $1`,
		`UPDATE reports SET resolved_at = now() - interval '1 day' WHERE id = $1`,
		`UPDATE reports SET reason = 'other' WHERE id = $1`,
		`UPDATE reports SET request_id = gen_random_uuid() WHERE id = $1`,
	} {
		if _, err := conn.Exec(ctx, stmt, rid); err == nil {
			t.Errorf("%q on a dismissed report worked; want the trigger to refuse it", stmt)
		}
	}
	// The foreign keys may still clear their columns.
	for _, stmt := range []string{
		`UPDATE reports SET request_id = NULL WHERE id = $1`,
		`UPDATE reports SET resolved_by = NULL WHERE id = $1`,
	} {
		if _, err := conn.Exec(ctx, stmt, rid); err != nil {
			t.Errorf("%q: %v; want it allowed (ON DELETE SET NULL)", stmt, err)
		}
	}
	if got := w.reportState(t, rid); got != "dismissed" {
		t.Errorf("state = %s, want dismissed", got)
	}
}
