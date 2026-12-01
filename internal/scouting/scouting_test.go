package scouting_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/v1d1tt/talent-bridge/internal/auth"
	"github.com/v1d1tt/talent-bridge/internal/auth/authtest"
	"github.com/v1d1tt/talent-bridge/internal/profile"
	"github.com/v1d1tt/talent-bridge/internal/scouting"
	"github.com/v1d1tt/talent-bridge/internal/server"
	"github.com/v1d1tt/talent-bridge/internal/store"
)

// noListCap is the default limits without the list-page cap: the paging
// tests read many pages of a list other tests also add to.
var noListCap = scouting.Limits{PerDay: scouting.DefaultLimits.PerDay, MaxPending: scouting.DefaultLimits.MaxPending}

type upProbe struct{}

func (upProbe) Probe(context.Context) (int64, error) { return 1, nil }

// world is the app with a database, the fake Google and the scouting
// service. Athletes in the list are written straight into the database
// (findable), so each test controls every profile and score.
type world struct {
	*authtest.Env
}

func newWorld(t *testing.T, limits scouting.Limits, opts ...func(*scouting.Service)) *world {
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
				sc := scouting.New(w.DB, profiles, limits)
				for _, o := range opts {
					o(sc)
				}
				app = server.New(server.Config{StaticDir: dir, Probe: upProbe{}, Version: "test", Auth: s,
					Profiles: profiles, Scouting: sc})
			})
			app.ServeHTTP(rw, r)
		})
	})
	return w
}

// sql runs one statement the app has no query for (hide a profile).
func (w *world) sql(t *testing.T, stmt string, args ...any) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, stmt, args...); err != nil {
		t.Fatal(err)
	}
}

// person is a signed-in user (coach or athlete).
type person struct {
	c    *http.Client
	id   string
	csrf string
}

func (w *world) as(t *testing.T, role auth.Role) person {
	t.Helper()
	c, me := w.As(t, role)
	return person{c, me.User.ID, me.CSRFToken}
}

// athleteSpec is one athlete to put in the database.
type athleteSpec struct {
	ageBand, region string
	discoverable    bool
	scores          map[string][]int // shot code -> scores of fast_bowling side-on sessions
}

// marks are the private details planted in an athlete, to search for.
type marks struct {
	googleEmail, contactEmail, phone, note, guardianEmail string
}

func (m marks) all() []string {
	return []string{m.googleEmail, m.contactEmail, m.phone, m.note, m.guardianEmail}
}

func token() string { return strings.ToLower(rand.Text()[:12]) }

func phone() string {
	n, _ := rand.Int(rand.Reader, big.NewInt(9_000_000_000))
	return fmt.Sprintf("+91%d", 1_000_000_000+n.Int64())
}

// findable writes an athlete with a profile into the database and returns
// the id and the planted private details. Every private field holds a
// unique marker; under 18 the guardian consent holds one too.
func (w *world) findable(t *testing.T, s athleteSpec) (string, marks) {
	t.Helper()
	ctx := context.Background()
	q := w.DB.Queries
	tok := token()
	m := marks{
		googleEmail:   "google-" + tok + "@example.com",
		contactEmail:  "contact-" + tok + "@example.com",
		phone:         phone(),
		note:          "note-" + tok,
		guardianEmail: "guardian-" + tok + "@example.com",
	}
	u, err := q.UpsertGoogleUser(ctx, store.UpsertGoogleUserParams{GoogleSub: "sub-" + tok, Email: m.googleEmail, DisplayName: "Athlete " + tok[:6]})
	if err != nil {
		t.Fatal(err)
	}
	must(t, q.SetUserRole(ctx, store.SetUserRoleParams{ID: u.ID, Role: store.NullUserRole{UserRole: store.UserRoleAthlete, Valid: true}}))
	must(t, q.UpsertProfile(ctx, store.UpsertProfileParams{
		UserID: u.ID, DisplayName: "Athlete " + tok[:6], Bio: "Bowls fast.",
		AgeBand: text(s.ageBand), Region: text(s.region),
		ContactEmail: text(m.contactEmail), ContactPhone: text(m.phone), ContactNote: text(m.note),
	}))
	if s.ageBand == "13_15" || s.ageBand == "16_17" {
		_, err := q.UpsertGuardianConsent(ctx, store.UpsertGuardianConsentParams{UserID: u.ID, GuardianEmail: m.guardianEmail})
		must(t, err)
	}
	must(t, q.SetDiscoverable(ctx, store.SetDiscoverableParams{UserID: u.ID, Discoverable: s.discoverable}))
	for shot, scores := range s.scores {
		row, err := q.GetShotByCode(ctx, shot)
		must(t, err)
		for _, n := range scores {
			_, err := q.CreateAnalysis(ctx, store.CreateAnalysisParams{
				UserID: u.ID, Fps: 30, FrameCount: 60, PoseSequence: []byte("not read"),
				ShotID:     pgtype.Int2{Int16: row.ID, Valid: true},
				Handedness: store.NullHandedness{Handedness: store.HandednessRight, Valid: true},
				View:       store.NullClipView{ClipView: store.ClipViewSideOn, Valid: true},
				Score:      pgtype.Int2{Int16: int16(n), Valid: true},
				Metrics:    []byte(`{"sheet":[],"matches":[],"plate":[]}`), Faults: []byte(`[]`),
				Phases: []byte(`{}`), DtwDistance: pgtype.Float4{Float32: 12, Valid: true},
			})
			must(t, err)
		}
	}
	return u.ID.String(), m
}

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// call sends a request and returns the status and the raw body.
func (w *world) call(t *testing.T, p person, method, path, body string) (int, string) {
	t.Helper()
	res := w.Do(t, p.c, method, path, body, p.csrf)
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func decode[T any](t *testing.T, body string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatalf("%v in %s", err, body)
	}
	return v
}

// The answer shapes the tests read.
type listRow struct {
	Athlete struct {
		AthleteID   string `json:"athlete_id"`
		DisplayName string `json:"display_name"`
		AgeBand     *struct {
			Code string `json:"code"`
		} `json:"age_band"`
		Region *struct {
			Code string `json:"code"`
		} `json:"region"`
		KeyFrames []struct{ URL string } `json:"key_frames"`
	} `json:"athlete"`
	BestScore *int `json:"best_score"`
	Shots     []struct {
		Code string `json:"code"`
		Best int    `json:"best"`
	} `json:"shots"`
}

type listPage struct {
	Athletes []listRow `json:"athletes"`
	Next     *string   `json:"next"`
}

// list reads every page of the list with the filters, limit rows a page,
// and returns the rows in order. It fails on a repeated athlete.
func (w *world) list(t *testing.T, coach person, filters url.Values, limit int) []listRow {
	t.Helper()
	var out []listRow
	seen := map[string]bool{}
	q := url.Values{}
	for k, v := range filters {
		q[k] = v
	}
	q.Set("limit", fmt.Sprint(limit))
	for range 10_000 {
		code, body := w.call(t, coach, http.MethodGet, "/api/scouting?"+q.Encode(), "")
		if code != http.StatusOK {
			t.Fatalf("GET /api/scouting?%s = %d %s", q.Encode(), code, body)
		}
		page := decode[listPage](t, body)
		if len(page.Athletes) > limit {
			t.Fatalf("page has %d rows, limit %d", len(page.Athletes), limit)
		}
		for _, r := range page.Athletes {
			if seen[r.Athlete.AthleteID] {
				t.Fatalf("athlete %s is on two pages", r.Athlete.AthleteID)
			}
			seen[r.Athlete.AthleteID] = true
			out = append(out, r)
		}
		if page.Next == nil {
			return out
		}
		q.Set("after", *page.Next)
	}
	t.Fatal("the list never ended")
	return nil
}

func ids(rows []listRow) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Athlete.AthleteID)
	}
	return out
}

func best(r listRow) int {
	if r.BestScore == nil {
		return -1
	}
	return *r.BestScore
}

// -------------------------------------------------------------- the list

func TestOnlyCoachesSeeTheList(t *testing.T) {
	w := newWorld(t, noListCap)
	for role, want := range map[auth.Role]int{auth.RoleNone: 403, auth.RoleAthlete: 403, auth.RoleAdmin: 403, auth.RoleCoach: 200} {
		p := w.as(t, role)
		if code, body := w.call(t, p, http.MethodGet, "/api/scouting", ""); code != want {
			t.Errorf("GET /api/scouting as %q = %d %s, want %d", role, code, body, want)
		}
	}
	if code, _ := w.call(t, person{c: w.Client(t)}, http.MethodGet, "/api/scouting", ""); code != http.StatusUnauthorized {
		t.Errorf("GET /api/scouting signed out = %d, want 401", code)
	}
}

func TestListShowsOnlyFindableAthletes(t *testing.T) {
	w := newWorld(t, noListCap)
	coach := w.as(t, auth.RoleCoach)
	shown, _ := w.findable(t, athleteSpec{ageBand: "18_22", region: "goa", discoverable: true})
	minor, _ := w.findable(t, athleteSpec{ageBand: "16_17", region: "goa", discoverable: true})
	off, _ := w.findable(t, athleteSpec{ageBand: "18_22", region: "goa", discoverable: false})
	hidden, _ := w.findable(t, athleteSpec{ageBand: "18_22", region: "goa", discoverable: true})
	w.sql(t, "UPDATE profiles SET hidden_at = now() WHERE user_id = $1", hidden)
	banned, _ := w.findable(t, athleteSpec{ageBand: "18_22", region: "goa", discoverable: true})
	w.sql(t, "UPDATE users SET banned_at = now() WHERE id = $1", banned)

	got := ids(w.list(t, coach, url.Values{"region": {"goa"}}, 50))
	for id, want := range map[string]bool{shown: true, minor: true, off: false, hidden: false, banned: false} {
		if slices.Contains(got, id) != want {
			t.Errorf("athlete %s in the list = %v, want %v", id, !want, want)
		}
	}
	if slices.Contains(got, coach.id) {
		t.Error("a coach is in the list")
	}
}

// The list rows carry no private detail: every planted marker is searched
// for in the raw answer.
func TestListHasNoPrivateDetail(t *testing.T) {
	w := newWorld(t, noListCap)
	coach := w.as(t, auth.RoleCoach)
	_, adult := w.findable(t, athleteSpec{ageBand: "23_plus", region: "kerala", discoverable: true, scores: map[string][]int{"fast_bowling": {40}}})
	_, minor := w.findable(t, athleteSpec{ageBand: "13_15", region: "kerala", discoverable: true, scores: map[string][]int{"fast_bowling": {41}}})
	code, body := w.call(t, coach, http.MethodGet, "/api/scouting?region=kerala&limit=50", "")
	if code != http.StatusOK {
		t.Fatalf("GET /api/scouting = %d %s", code, body)
	}
	for _, m := range append(adult.all(), minor.all()...) {
		if strings.Contains(body, m) || strings.Contains(body, strings.TrimPrefix(m, "+91")) {
			t.Errorf("the scouting list answer contains the private detail %q", m)
		}
	}
}

func TestBestScorePerShotAndOrder(t *testing.T) {
	w := newWorld(t, noListCap)
	coach := w.as(t, auth.RoleCoach)
	a, _ := w.findable(t, athleteSpec{ageBand: "18_22", region: "sikkim", discoverable: true,
		scores: map[string][]int{"fast_bowling": {30, 71, 55}, "cover_drive": {64}}})
	b, _ := w.findable(t, athleteSpec{ageBand: "18_22", region: "sikkim", discoverable: true,
		scores: map[string][]int{"cover_drive": {88}}})
	none, _ := w.findable(t, athleteSpec{ageBand: "18_22", region: "sikkim", discoverable: true})

	rows := w.list(t, coach, url.Values{"region": {"sikkim"}}, 50)
	at := func(id string) (int, listRow) {
		for i, r := range rows {
			if r.Athlete.AthleteID == id {
				return i, r
			}
		}
		t.Fatalf("athlete %s is not in the list", id)
		return 0, listRow{}
	}
	ia, ra := at(a)
	ib, rb := at(b)
	in, rn := at(none)
	if best(ra) != 71 || best(rb) != 88 || rn.BestScore != nil {
		t.Errorf("best scores = %d, %d, %v; want 71, 88, null", best(ra), best(rb), rn.BestScore)
	}
	if ib >= ia || ia >= in {
		t.Errorf("order = b %d, a %d, none %d; want best score first, no score last", ib, ia, in)
	}
	if len(ra.Shots) != 2 || ra.Shots[0].Code != "fast_bowling" || ra.Shots[0].Best != 71 || ra.Shots[1].Code != "cover_drive" || ra.Shots[1].Best != 64 {
		t.Errorf("shots of a = %+v, want fast_bowling 71 then cover_drive 64", ra.Shots)
	}
	if ra.Athlete.KeyFrames == nil {
		t.Error("key_frames is null, want a list")
	}
	// Every row is in order: best score down, then athlete id up.
	for i := 1; i < len(rows); i++ {
		p, c := rows[i-1], rows[i]
		if best(p) < best(c) || (best(p) == best(c) && p.Athlete.AthleteID > c.Athlete.AthleteID) {
			t.Fatalf("rows %d and %d are out of order", i-1, i)
		}
	}
}

func TestFilters(t *testing.T) {
	w := newWorld(t, noListCap)
	coach := w.as(t, auth.RoleCoach)
	fast60, _ := w.findable(t, athleteSpec{ageBand: "16_17", region: "assam", discoverable: true, scores: map[string][]int{"fast_bowling": {60}}})
	fast20, _ := w.findable(t, athleteSpec{ageBand: "18_22", region: "assam", discoverable: true, scores: map[string][]int{"fast_bowling": {20}}})
	drive90, _ := w.findable(t, athleteSpec{ageBand: "18_22", region: "assam", discoverable: true, scores: map[string][]int{"cover_drive": {90}, "fast_bowling": {10}}})
	other, _ := w.findable(t, athleteSpec{ageBand: "18_22", region: "bihar", discoverable: true, scores: map[string][]int{"fast_bowling": {60}}})
	unscored, _ := w.findable(t, athleteSpec{ageBand: "18_22", region: "assam", discoverable: true})
	mine := []string{fast60, fast20, drive90, other, unscored}

	for _, tc := range []struct {
		name    string
		filters url.Values
		want    []string // of mine, in this order
	}{
		{"region", url.Values{"region": {"assam"}}, []string{drive90, fast60, fast20, unscored}},
		{"shot: its best decides, the unscored go", url.Values{"region": {"assam"}, "shot": {"fast_bowling"}}, []string{fast60, fast20, drive90}},
		{"shot and score range", url.Values{"region": {"assam"}, "shot": {"fast_bowling"}, "min": {"15"}, "max": {"60"}}, []string{fast60, fast20}},
		{"score range on the best of any shot", url.Values{"region": {"assam"}, "min": {"50"}}, []string{drive90, fast60}},
		{"max only drops the unscored", url.Values{"region": {"assam"}, "max": {"59"}}, []string{fast20}},
		{"age band", url.Values{"region": {"assam"}, "age_band": {"16_17"}}, []string{fast60}},
		{"another region", url.Values{"region": {"bihar"}, "shot": {"fast_bowling"}, "min": {"60"}, "max": {"60"}}, []string{other}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, id := range ids(w.list(t, coach, tc.filters, 50)) {
				if slices.Contains(mine, id) {
					got = append(got, id)
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestBadFiltersAreRefused(t *testing.T) {
	w := newWorld(t, noListCap)
	coach := w.as(t, auth.RoleCoach)
	for q, want := range map[string]int{
		"shot=no_such_shot":                   422,
		"region=atlantis":                     422,
		"age_band=99_plus":                    422,
		"min=-1":                              422,
		"max=101":                             422,
		"min=70&max=20":                       422,
		"min=ten":                             422,
		"limit=0":                             422,
		"limit=51":                            422,
		"after=not-a-cursor":                  400,
		"after=" + url.QueryEscape(`{"b":1}`): 400,
	} {
		if code, body := w.call(t, coach, http.MethodGet, "/api/scouting?"+q, ""); code != want {
			t.Errorf("GET /api/scouting?%s = %d %s, want %d", q, code, body, want)
		}
	}
}

// Paging through small pages gives each athlete once, in order, with all
// of this test's athletes, also when many share a best score.
func TestPaging(t *testing.T) {
	w := newWorld(t, noListCap)
	coach := w.as(t, auth.RoleCoach)
	var mine []string
	for i := range 7 {
		s := athleteSpec{ageBand: "23_plus", region: "mizoram", discoverable: true, scores: map[string][]int{"fast_bowling": {50 + i%2}}}
		if i == 6 {
			s.scores = nil
		}
		id, _ := w.findable(t, s)
		mine = append(mine, id)
	}
	rows := w.list(t, coach, url.Values{"region": {"mizoram"}}, 2)
	got := ids(rows)
	for _, id := range mine {
		if !slices.Contains(got, id) {
			t.Errorf("athlete %s is missing from the pages", id)
		}
	}
	for i := 1; i < len(rows); i++ {
		p, c := rows[i-1], rows[i]
		if best(p) < best(c) || (best(p) == best(c) && p.Athlete.AthleteID > c.Athlete.AthleteID) {
			t.Fatalf("rows %d and %d are out of order across pages", i-1, i)
		}
	}
}

// ------------------------------------------------------ contact requests

type sentItem struct {
	ID      string `json:"id"`
	State   string `json:"state"`
	Message string `json:"message"`
	Athlete *struct {
		AthleteID   string `json:"athlete_id"`
		DisplayName string `json:"display_name"`
	} `json:"athlete"`
	Contact *struct {
		Email string `json:"email"`
		Phone string `json:"phone"`
		Note  string `json:"note"`
	} `json:"contact"`
}

type inboxItem struct {
	ID        string `json:"id"`
	State     string `json:"state"`
	CoachName string `json:"coach_name"`
	Message   string `json:"message"`
	Contact   *struct {
		Email string `json:"email"`
		Phone string `json:"phone"`
	} `json:"contact"`
}

// asAthlete signs in as an athlete who already exists in the database.
// The fake Google signs in by sub; findable used "sub-<token>".
func (w *world) asAthlete(t *testing.T, id string) person {
	t.Helper()
	ctx := context.Background()
	var uid pgtype.UUID
	must(t, uid.Scan(id))
	sub, email, name := "", "", ""
	conn, err := pgx.Connect(ctx, os.Getenv("TEST_DATABASE_URL"))
	must(t, err)
	defer func() { _ = conn.Close(ctx) }()
	must(t, conn.QueryRow(ctx, "SELECT google_sub, email, display_name FROM users WHERE id = $1", uid).Scan(&sub, &email, &name))
	c := w.Client(t)
	ident := authtest.NewIdentity()
	ident.Sub, ident.Email, ident.Name = sub, email, name
	w.SignIn(t, c, ident)
	me := w.Me(t, c)
	if me.User.ID != id {
		t.Fatalf("signed in as %s, want %s", me.User.ID, id)
	}
	return person{c, id, me.CSRFToken}
}

func request(athlete, message, email, phone string) string {
	b, _ := json.Marshal(map[string]string{"athlete_id": athlete, "message": message, "email": email, "phone": phone})
	return string(b)
}

func (w *world) send(t *testing.T, coach person, athlete string, want int) string {
	t.Helper()
	code, body := w.call(t, coach, http.MethodPost, "/api/contact-requests", request(athlete, "Saw your fast bowling. Trials on Sunday?", "coach-"+token()+"@club.example", "+91 98765 43210"))
	if code != want {
		t.Fatalf("POST /api/contact-requests = %d %s, want %d", code, body, want)
	}
	if want != http.StatusCreated {
		return body
	}
	return decode[struct {
		ID string `json:"id"`
	}](t, body).ID
}

func (w *world) act(t *testing.T, p person, id, action string, want int) string {
	t.Helper()
	code, body := w.call(t, p, http.MethodPost, "/api/contact-requests/"+id+"/"+action, "")
	if code != want {
		t.Fatalf("%s %s = %d %s, want %d", action, id, code, body, want)
	}
	return body
}

// The whole flow: nothing private before accept, the chosen details of
// each side after it, and never the guardian's or the Google email.
func TestContactDetailsOnlyAfterAccept(t *testing.T) {
	w := newWorld(t, noListCap)
	coach := w.as(t, auth.RoleCoach)
	athleteID, m := w.findable(t, athleteSpec{ageBand: "16_17", region: "punjab", discoverable: true})
	coachEmail := "coach-" + token() + "@club.example"
	code, created := w.call(t, coach, http.MethodPost, "/api/contact-requests", request(athleteID, "Trials on Sunday?", coachEmail, "+91 98765 43210"))
	if code != http.StatusCreated {
		t.Fatalf("send = %d %s", code, created)
	}
	reqID := decode[sentItem](t, created).ID
	athlete := w.asAthlete(t, athleteID)

	noAthleteSecrets := func(where, body string) {
		t.Helper()
		for _, s := range m.all() {
			if strings.Contains(body, s) || strings.Contains(body, strings.TrimPrefix(s, "+91")) {
				t.Errorf("%s contains the athlete's private detail %q", where, s)
			}
		}
	}
	noAthleteSecrets("the create answer", created)

	_, sent := w.call(t, coach, http.MethodGet, "/api/contact-requests/sent", "")
	noAthleteSecrets("the sent list before accept", sent)
	_, inbox := w.call(t, athlete, http.MethodGet, "/api/contact-requests/inbox", "")
	if strings.Contains(inbox, coachEmail) || strings.Contains(inbox, "9876543210") {
		t.Error("the inbox shows the coach's contact details before accept")
	}
	items := decode[struct {
		Requests []inboxItem `json:"requests"`
		Pending  int         `json:"pending"`
	}](t, inbox)
	if items.Pending != 1 || len(items.Requests) != 1 || items.Requests[0].State != "pending" || items.Requests[0].Message != "Trials on Sunday?" || items.Requests[0].Contact != nil {
		t.Errorf("inbox before accept = %s", inbox)
	}

	accepted := w.act(t, athlete, reqID, "accept", http.StatusOK)
	noAthleteSecrets("the accept answer", accepted)

	_, sent = w.call(t, coach, http.MethodGet, "/api/contact-requests/sent", "")
	list := decode[struct {
		Requests []sentItem `json:"requests"`
	}](t, sent)
	if len(list.Requests) != 1 || list.Requests[0].Contact == nil {
		t.Fatalf("sent list after accept = %s", sent)
	}
	got := list.Requests[0]
	if got.State != "accepted" || got.Contact.Email != m.contactEmail || got.Contact.Phone != m.phone || got.Contact.Note != m.note || got.Athlete == nil || got.Athlete.AthleteID != athleteID {
		t.Errorf("sent list after accept = %s", sent)
	}
	for _, s := range []string{m.googleEmail, m.guardianEmail} {
		if strings.Contains(sent, s) {
			t.Errorf("the sent list shows %q, which is never shared", s)
		}
	}
	_, inbox = w.call(t, athlete, http.MethodGet, "/api/contact-requests/inbox", "")
	after := decode[struct {
		Requests []inboxItem `json:"requests"`
	}](t, inbox)
	if c := after.Requests[0].Contact; c == nil || c.Email != coachEmail || c.Phone != "+919876543210" {
		t.Errorf("inbox after accept = %s", inbox)
	}
}

// Review finding R1: the sent list shows an athlete's card (name, bio, key
// frame pictures) only while the athlete is in the scouting list, or after
// they accepted this coach's request. Discoverable off, hidden by the admin,
// or banned: the card goes. After a hide or ban it goes even if accepted.
func TestSentListDropsTheCardOfAnAthleteWhoLeftTheList(t *testing.T) {
	w := newWorld(t, noListCap)
	coach := w.as(t, auth.RoleCoach)
	card := func(athleteID string) bool {
		t.Helper()
		_, body := w.call(t, coach, http.MethodGet, "/api/contact-requests/sent", "")
		for _, r := range decode[struct {
			Requests []sentItem `json:"requests"`
		}](t, body).Requests {
			if r.Athlete != nil && r.Athlete.AthleteID == athleteID {
				return true
			}
		}
		return false
	}
	pending := func() string {
		id, _ := w.findable(t, athleteSpec{ageBand: "16_17", region: "goa", discoverable: true})
		w.send(t, coach, id, http.StatusCreated)
		if !card(id) {
			t.Fatal("the sent list has no card for a findable athlete")
		}
		return id
	}
	accepted := func() string {
		id, _ := w.findable(t, athleteSpec{ageBand: "18_22", region: "goa", discoverable: true})
		req := w.send(t, coach, id, http.StatusCreated)
		w.act(t, w.asAthlete(t, id), req, "accept", http.StatusOK)
		return id
	}

	for name, leave := range map[string]string{
		"discoverable off": "UPDATE profiles SET discoverable = false WHERE user_id = $1",
		"hidden":           "UPDATE profiles SET hidden_at = now() WHERE user_id = $1",
		"banned":           "UPDATE users SET banned_at = now() WHERE id = $1",
	} {
		t.Run("pending, "+name, func(t *testing.T) {
			id := pending()
			w.sql(t, leave, id)
			if card(id) {
				t.Errorf("the sent list still shows the card after %s", name)
			}
		})
	}
	t.Run("accepted, discoverable off: the card stays", func(t *testing.T) {
		id := accepted()
		w.sql(t, "UPDATE profiles SET discoverable = false WHERE user_id = $1", id)
		if !card(id) {
			t.Error("the sent list lost the card of an athlete who accepted")
		}
	})
	t.Run("accepted, hidden: the card goes", func(t *testing.T) {
		id := accepted()
		w.sql(t, "UPDATE profiles SET hidden_at = now() WHERE user_id = $1", id)
		if card(id) {
			t.Error("the sent list still shows the card of a hidden athlete")
		}
	})
}

// Only the allowed transitions, by the right side, on the API.
func TestTransitionsOnTheAPI(t *testing.T) {
	w := newWorld(t, noListCap)
	coach := w.as(t, auth.RoleCoach)
	otherCoach := w.as(t, auth.RoleCoach)
	stranger := w.as(t, auth.RoleAthlete)

	newRequest := func() (string, person) {
		id, _ := w.findable(t, athleteSpec{ageBand: "18_22", region: "goa", discoverable: true})
		return w.send(t, coach, id, http.StatusCreated), w.asAthlete(t, id)
	}

	// Each end state refuses every action.
	for _, end := range []string{"accept", "decline", "withdraw"} {
		t.Run("after "+end, func(t *testing.T) {
			req, athlete := newRequest()
			if end == "withdraw" {
				w.act(t, coach, req, end, http.StatusOK)
			} else {
				w.act(t, athlete, req, end, http.StatusOK)
			}
			w.act(t, athlete, req, "accept", http.StatusConflict)
			w.act(t, athlete, req, "decline", http.StatusConflict)
			w.act(t, coach, req, "withdraw", http.StatusConflict)
		})
	}
	t.Run("the wrong side or a stranger", func(t *testing.T) {
		req, athlete := newRequest()
		w.act(t, coach, req, "accept", http.StatusForbidden)     // a coach route? no: the athlete's
		w.act(t, athlete, req, "withdraw", http.StatusForbidden) // the coach's
		w.act(t, stranger, req, "accept", http.StatusNotFound)
		w.act(t, otherCoach, req, "withdraw", http.StatusNotFound)
		w.act(t, athlete, "00000000-0000-0000-0000-000000000000", "accept", http.StatusNotFound)
		w.act(t, athlete, "not-a-uuid", "accept", http.StatusNotFound)
		w.act(t, athlete, req, "accept", http.StatusOK) // still pending after all that
	})
	t.Run("no CSRF token", func(t *testing.T) {
		req, athlete := newRequest()
		athlete.csrf = ""
		w.act(t, athlete, req, "accept", http.StatusForbidden)
	})
}

// The database refuses a state change the server would never make.
func TestDatabaseGuardsTheStates(t *testing.T) {
	w := newWorld(t, noListCap)
	coach := w.as(t, auth.RoleCoach)
	id, _ := w.findable(t, athleteSpec{ageBand: "18_22", region: "goa", discoverable: true})
	req := w.send(t, coach, id, http.StatusCreated)
	w.act(t, w.asAthlete(t, id), req, "decline", http.StatusOK)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, os.Getenv("TEST_DATABASE_URL"))
	must(t, err)
	defer func() { _ = conn.Close(ctx) }()
	for _, stmt := range []string{
		"UPDATE contact_requests SET state = 'accepted', decided_at = now() WHERE id = $1",
		"UPDATE contact_requests SET state = 'pending', decided_at = NULL WHERE id = $1",
		"UPDATE contact_requests SET message = 'changed' WHERE id = $1",
	} {
		if _, err := conn.Exec(ctx, stmt, req); err == nil {
			t.Errorf("%q on a declined request worked; want the trigger to refuse it", stmt)
		}
	}
}

func TestWhoCanBeAsked(t *testing.T) {
	w := newWorld(t, noListCap)
	coach := w.as(t, auth.RoleCoach)
	off, _ := w.findable(t, athleteSpec{ageBand: "18_22", region: "goa", discoverable: false})
	other := w.as(t, auth.RoleCoach)
	w.send(t, coach, off, http.StatusNotFound)
	w.send(t, coach, other.id, http.StatusNotFound)
	w.send(t, coach, "00000000-0000-0000-0000-000000000000", http.StatusNotFound)

	id, _ := w.findable(t, athleteSpec{ageBand: "18_22", region: "goa", discoverable: true})
	first := w.send(t, coach, id, http.StatusCreated)
	if b := w.send(t, coach, id, http.StatusConflict); !strings.Contains(b, "already_asked") {
		t.Errorf("a second pending request = %s, want already_asked", b)
	}
	w.act(t, coach, first, "withdraw", http.StatusOK)
	second := w.send(t, coach, id, http.StatusCreated) // after a withdraw, ask again
	w.act(t, w.asAthlete(t, id), second, "decline", http.StatusOK)
	if b := w.send(t, coach, id, http.StatusConflict); !strings.Contains(b, "declined") {
		t.Errorf("a request after a decline = %s, want declined (final)", b)
	}
	w.send(t, other, id, http.StatusCreated) // another coach still may
}

func TestRequestInputChecks(t *testing.T) {
	w := newWorld(t, noListCap)
	coach := w.as(t, auth.RoleCoach)
	id, _ := w.findable(t, athleteSpec{ageBand: "18_22", region: "goa", discoverable: true})
	for name, tc := range map[string]struct {
		body string
		want int
	}{
		"empty message":     {request(id, "  ", "a@b.example", ""), 422},
		"long message":      {request(id, strings.Repeat("a", 501), "a@b.example", ""), 422},
		"control character": {request(id, "hi\u202e", "a@b.example", ""), 422},
		"bad email":         {request(id, "hi", "not an email", ""), 422},
		"bad phone":         {request(id, "hi", "a@b.example", "12"), 422},
		"bad athlete id":    {request("x", "hi", "a@b.example", ""), 404},
		"unknown field":     {`{"athlete_id":"` + id + `","message":"hi","email":"a@b.example","state":"accepted"}`, 400},
		"not JSON":          {`hello`, 400},
	} {
		if code, body := w.call(t, coach, http.MethodPost, "/api/contact-requests", tc.body); code != tc.want {
			t.Errorf("%s: = %d %s, want %d", name, code, body, tc.want)
		}
	}
	// A message on several lines is fine; the phone is optional.
	if code, body := w.call(t, coach, http.MethodPost, "/api/contact-requests", request(id, "Line one.\nLine two.", "a@b.example", "")); code != http.StatusCreated {
		t.Errorf("a two-line message without phone = %d %s", code, body)
	}
}

// ------------------------------------------------------------ the limits

func TestLimitsPerCoach(t *testing.T) {
	w := newWorld(t, scouting.Limits{PerDay: 3, MaxPending: 2})
	coach := w.as(t, auth.RoleCoach)
	athletes := make([]string, 5)
	for i := range athletes {
		athletes[i], _ = w.findable(t, athleteSpec{ageBand: "18_22", region: "goa", discoverable: true})
	}
	r0 := w.send(t, coach, athletes[0], http.StatusCreated)
	w.send(t, coach, athletes[1], http.StatusCreated)
	if b := w.send(t, coach, athletes[2], http.StatusTooManyRequests); !strings.Contains(b, "too_many_pending") {
		t.Errorf("third pending = %s, want too_many_pending", b)
	}
	w.act(t, coach, r0, "withdraw", http.StatusOK)
	r2 := w.send(t, coach, athletes[2], http.StatusCreated) // 3 today, 2 pending
	w.act(t, coach, r2, "withdraw", http.StatusOK)
	if b := w.send(t, coach, athletes[3], http.StatusTooManyRequests); !strings.Contains(b, "daily_limit") {
		t.Errorf("fourth today = %s, want daily_limit", b)
	}
	// Another coach has their own limits.
	w.send(t, w.as(t, auth.RoleCoach), athletes[4], http.StatusCreated)
}

// Many requests at once from one coach cannot pass the limit together.
// Several rounds, each with a fresh coach, so a race shows up reliably.
func TestLimitHoldsUnderConcurrentRequests(t *testing.T) {
	// A pause between the count and the insert: without the per-coach lock,
	// every request would count the same pending requests and pass.
	w := newWorld(t, scouting.Limits{PerDay: 100, MaxPending: 2}, func(s *scouting.Service) {
		s.SetAfterCount(func() { time.Sleep(20 * time.Millisecond) })
	})
	athletes := make([]string, 12)
	for i := range athletes {
		athletes[i], _ = w.findable(t, athleteSpec{ageBand: "18_22", region: "goa", discoverable: true})
	}
	for round := range 4 {
		coach := w.as(t, auth.RoleCoach)
		var wg sync.WaitGroup
		start := make(chan struct{})
		codes := make(chan int, len(athletes))
		for _, id := range athletes {
			wg.Go(func() {
				<-start
				res := w.Do(t, coach.c, http.MethodPost, "/api/contact-requests", request(id, "hi", "a@b.example", ""), coach.csrf)
				_ = res.Body.Close()
				codes <- res.StatusCode
			})
		}
		close(start)
		wg.Wait()
		close(codes)
		created := 0
		for c := range codes {
			if c == http.StatusCreated {
				created++
			} else if c != http.StatusTooManyRequests {
				t.Errorf("round %d: a concurrent request = %d", round, c)
			}
		}
		if created != 2 {
			t.Errorf("round %d: %d requests were created at once, want 2 (the pending limit)", round, created)
		}
	}
}

// The queries themselves never read contact details for a request that is
// not accepted: this checks the SQL gate alone, without the server's second
// check on the state.
func TestQueriesGateContactDetailsOnAccepted(t *testing.T) {
	w := newWorld(t, noListCap)
	ctx := context.Background()
	coach := w.as(t, auth.RoleCoach)
	var coachID pgtype.UUID
	must(t, coachID.Scan(coach.id))
	for _, end := range []string{"pending", "decline", "withdraw", "accept"} {
		id, _ := w.findable(t, athleteSpec{ageBand: "18_22", region: "goa", discoverable: true})
		req := w.send(t, coach, id, http.StatusCreated)
		switch end {
		case "withdraw":
			w.act(t, coach, req, end, http.StatusOK)
		case "decline", "accept":
			w.act(t, w.asAthlete(t, id), req, end, http.StatusOK)
		}
		var athleteID pgtype.UUID
		must(t, athleteID.Scan(id))
		sent, err := w.DB.Queries.CoachSentRequests(ctx, store.CoachSentRequestsParams{CoachID: coachID, Limit: 1000})
		must(t, err)
		inbox, err := w.DB.Queries.AthleteInbox(ctx, store.AthleteInboxParams{AthleteID: athleteID, Limit: 10})
		must(t, err)
		want := end == "accept"
		for _, r := range sent {
			if r.ID.String() == req && (r.SharedEmail.Valid != want || r.SharedPhone.Valid != want || r.SharedNote.Valid != want) {
				t.Errorf("%s: CoachSentRequests read the athlete's details = %v, want %v", end, r.SharedEmail.Valid, want)
			}
		}
		if len(inbox) != 1 || inbox[0].SharedEmail.Valid != want || inbox[0].SharedPhone.Valid != want {
			t.Errorf("%s: AthleteInbox read the coach's details = %+v, want %v", end, inbox, want)
		}
	}
}

func TestListPagesPerMinute(t *testing.T) {
	w := newWorld(t, scouting.Limits{PerDay: 10, MaxPending: 30, ListPerMinute: 2})
	coach := w.as(t, auth.RoleCoach)
	for i, want := range []int{200, 200, 429} {
		if code, body := w.call(t, coach, http.MethodGet, "/api/scouting?limit=1", ""); code != want {
			t.Errorf("page %d = %d %s, want %d", i+1, code, body, want)
		}
	}
	// Each coach has their own count.
	if code, _ := w.call(t, w.as(t, auth.RoleCoach), http.MethodGet, "/api/scouting?limit=1", ""); code != http.StatusOK {
		t.Errorf("another coach's first page = %d, want 200", code)
	}
}
