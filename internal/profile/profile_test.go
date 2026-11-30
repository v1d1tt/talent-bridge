package profile_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/v1d1tt/talent-bridge/internal/auth"
	"github.com/v1d1tt/talent-bridge/internal/auth/authtest"
	"github.com/v1d1tt/talent-bridge/internal/auth/fakegoogle"
	"github.com/v1d1tt/talent-bridge/internal/blob"
	"github.com/v1d1tt/talent-bridge/internal/profile"
	"github.com/v1d1tt/talent-bridge/internal/server"
	"github.com/v1d1tt/talent-bridge/internal/store"
)

type upProbe struct{}

func (upProbe) Probe(context.Context) (int64, error) { return 1, nil }

// world is the app with a database, the fake Google and, when
// TEST_BLOB_URL is set, Azurite (so key frame URLs are signed).
type world struct {
	*authtest.Env
	svc   *profile.Service
	blobs bool
}

func newWorld(t *testing.T) *world {
	t.Helper()
	var bs *blob.Store
	if u := os.Getenv("TEST_BLOB_URL"); u != "" {
		cfg := blob.Config{AccountURL: u, Container: "t-" + strings.ToLower(rand.Text()[:12]), AccountKey: blob.AzuriteKey}
		if err := blob.SetupDev(context.Background(), cfg, []string{"https://localhost"}); err != nil {
			t.Fatal(err)
		}
		var err error
		if bs, err = blob.New(cfg); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	w := &world{blobs: bs != nil}
	var once sync.Once
	var app http.Handler
	w.Env = authtest.New(t, func(s *auth.Service) http.Handler {
		return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			once.Do(func() {
				app = server.New(server.Config{StaticDir: dir, Probe: upProbe{}, Version: "test", Auth: s, Profiles: w.svc})
			})
			app.ServeHTTP(rw, r)
		})
	})
	w.svc = profile.New(w.DB, bs)
	return w
}

// athlete is one signed-in athlete with its own browser.
type athlete struct {
	c    *http.Client
	me   authtest.Me
	id   fakegoogle.Identity
	uuid pgtype.UUID
}

func (w *world) athlete(t *testing.T) athlete {
	t.Helper()
	a := athlete{c: w.Client(t), id: authtest.NewIdentity()}
	w.SignIn(t, a.c, a.id)
	me := w.Me(t, a.c)
	res := w.Do(t, a.c, "POST", "/api/me/role", `{"role":"athlete"}`, me.CSRFToken)
	_ = res.Body.Close()
	a.me = w.Me(t, a.c)
	if err := a.uuid.Scan(a.me.User.ID); err != nil {
		t.Fatal(err)
	}
	return a
}

type own struct {
	Saved        bool    `json:"saved"`
	DisplayName  string  `json:"display_name"`
	AgeBand      *string `json:"age_band"`
	Region       *string `json:"region"`
	Handedness   *string `json:"handedness"`
	Bio          string  `json:"bio"`
	Discoverable bool    `json:"discoverable"`
	Contact      struct {
		Email, Phone, Note string
	} `json:"contact"`
	KeyFrameIDs []string `json:"key_frame_ids"`
	Consent     *struct {
		GuardianEmail string `json:"guardian_email"`
	} `json:"guardian_consent"`
	ConsentNeeded bool `json:"consent_needed"`
	Choices       []struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	} `json:"key_frame_choices"`
	Options struct {
		AgeBands []struct {
			Code    string `json:"code"`
			Under18 bool   `json:"under_18"`
		} `json:"age_bands"`
		Regions []struct{ Code, Kind string } `json:"regions"`
	} `json:"options"`
}

type refusal struct {
	Error   string `json:"error"`
	Message string `json:"message"`
}

func decode[T any](t *testing.T, res *http.Response) T {
	t.Helper()
	defer func() { _ = res.Body.Close() }()
	var v T
	if err := json.NewDecoder(res.Body).Decode(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// call sends a request as the athlete with its CSRF token and checks the code.
func (w *world) call(t *testing.T, a athlete, method, path string, body any, want int) *http.Response {
	t.Helper()
	s := ""
	if body != nil {
		s = mustJSON(t, body)
	}
	res := w.Do(t, a.c, method, path, s, a.me.CSRFToken)
	if res.StatusCode != want {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("%s %s = %d, want %d: %s", method, path, res.StatusCode, want, b)
	}
	return res
}

func (w *world) get(t *testing.T, a athlete) own {
	t.Helper()
	return decode[own](t, w.call(t, a, "GET", "/api/profile", nil, 200))
}

// details is a valid save body; change fields in the test.
func details(ageBand string) map[string]any {
	return map[string]any{
		"display_name": "Rohan S.", "age_band": ageBand, "region": "delhi", "handedness": "right",
		"bio":           "Opening bat.\nClub cricket in Delhi.",
		"contact":       map[string]string{"email": "rohan.contact@example.com", "phone": "+91 98765 43210", "note": "Club: Delhi Blues"},
		"key_frame_ids": []string{},
	}
}

func (w *world) refused(t *testing.T, a athlete, method, path string, body any, code int, reason string) {
	t.Helper()
	r := decode[refusal](t, w.call(t, a, method, path, body, code))
	if r.Error != reason {
		t.Errorf("%s %s: error = %q, want %q (%s)", method, path, r.Error, reason, r.Message)
	}
}

func on(v bool) map[string]bool { return map[string]bool{"discoverable": v} }

func TestNewProfileIsPrivateAndPrefilled(t *testing.T) {
	w := newWorld(t)
	a := w.athlete(t)
	p := w.get(t, a)
	if p.Saved || p.Discoverable {
		t.Errorf("new profile: saved=%v discoverable=%v, want both false", p.Saved, p.Discoverable)
	}
	if p.DisplayName != a.id.Name {
		t.Errorf("display name = %q, want the Google name %q", p.DisplayName, a.id.Name)
	}
	if p.Contact.Email != "" {
		t.Errorf("contact email = %q: the Google email must never be filled in", p.Contact.Email)
	}
	var bands []string
	for _, b := range p.Options.AgeBands {
		bands = append(bands, fmt.Sprintf("%s:%v", b.Code, b.Under18))
	}
	if got := strings.Join(bands, " "); got != "13_15:true 16_17:true 18_22:false 23_plus:false" {
		t.Errorf("age bands = %s", got)
	}
	kinds := map[string]int{}
	for _, r := range p.Options.Regions {
		kinds[r.Kind]++
	}
	if kinds["state"] != 28 || kinds["union_territory"] != 8 || kinds["outside_india"] != 1 {
		t.Errorf("regions by kind = %v, want 28 states, 8 union territories, 1 outside India", kinds)
	}
}

func TestSaveAndReadBack(t *testing.T) {
	w := newWorld(t)
	a := w.athlete(t)
	body := details("18_22")
	body["bio"] = "  Opening bat.\r\nClub cricket.  "
	p := decode[own](t, w.call(t, a, "PUT", "/api/profile", body, 200))
	if !p.Saved || p.DisplayName != "Rohan S." || *p.AgeBand != "18_22" || *p.Region != "delhi" || *p.Handedness != "right" {
		t.Errorf("saved profile = %+v", p)
	}
	if p.Bio != "Opening bat.\nClub cricket." {
		t.Errorf("bio = %q", p.Bio)
	}
	if p.Contact.Phone != "+919876543210" || p.Contact.Email != "rohan.contact@example.com" || p.Contact.Note != "Club: Delhi Blues" {
		t.Errorf("contact = %+v", p.Contact)
	}
	if p.Discoverable {
		t.Error("saving details turned discoverable on")
	}

	// Clearing optional fields stores nothing for them.
	p = decode[own](t, w.call(t, a, "PUT", "/api/profile", map[string]any{"display_name": "R"}, 200))
	if p.AgeBand != nil || p.Region != nil || p.Handedness != nil || p.Contact.Phone != "" || p.Bio != "" {
		t.Errorf("after clearing: %+v", p)
	}
}

func TestSaveRefusesBadDetails(t *testing.T) {
	w := newWorld(t)
	a := w.athlete(t)
	for _, tc := range []struct {
		name, field string
		value       any
		reason      string
	}{
		{"empty name", "display_name", "  ", "bad_display_name"},
		{"long name", "display_name", strings.Repeat("x", 41), "bad_display_name"},
		{"name with newline", "display_name", "a\nb", "bad_display_name"},
		{"backwards text", "display_name", "abc\u202Edef", "bad_display_name"},
		{"long bio", "bio", strings.Repeat("x", 501), "bad_bio"},
		{"control char in bio", "bio", "a\x00b", "bad_bio"},
		{"unknown age band", "age_band", "19_25", "bad_age_band"},
		{"unknown region", "region", "atlantis", "bad_region"},
		{"bad handedness", "handedness", "both", "bad_handedness"},
		{"bad email", "contact", map[string]string{"email": "nope"}, "bad_email"},
		{"short phone", "contact", map[string]string{"phone": "12345"}, "bad_phone"},
		{"letters in phone", "contact", map[string]string{"phone": "98765 call me"}, "bad_phone"},
		{"long note", "contact", map[string]string{"note": strings.Repeat("x", 201)}, "bad_note"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := details("18_22")
			body[tc.field] = tc.value
			w.refused(t, a, "PUT", "/api/profile", body, 422, tc.reason)
		})
	}
	// discoverable cannot ride along on the details: unknown fields are refused.
	body := details("18_22")
	body["discoverable"] = true
	w.refused(t, a, "PUT", "/api/profile", body, 400, "bad_json")
	if w.get(t, a).Saved {
		t.Error("a refused save stored a profile")
	}
}

func TestDiscoverableRules(t *testing.T) {
	w := newWorld(t)
	a := w.athlete(t)
	// Off is always allowed, even with no profile.
	w.call(t, a, "PUT", "/api/profile/discoverable", on(false), 200)
	w.refused(t, a, "PUT", "/api/profile/discoverable", on(true), 409, "save_first")
	w.refused(t, a, "PUT", "/api/profile/discoverable", map[string]any{}, 422, "bad_discoverable")

	body := details("")
	w.call(t, a, "PUT", "/api/profile", body, 200)
	w.refused(t, a, "PUT", "/api/profile/discoverable", on(true), 422, "age_band_required")

	body = details("23_plus")
	body["contact"] = map[string]string{"email": "x@example.com"}
	w.call(t, a, "PUT", "/api/profile", body, 200)
	w.refused(t, a, "PUT", "/api/profile/discoverable", on(true), 422, "phone_required")

	w.call(t, a, "PUT", "/api/profile", details("23_plus"), 200)
	if p := decode[own](t, w.call(t, a, "PUT", "/api/profile/discoverable", on(true), 200)); !p.Discoverable {
		t.Fatal("an adult with a phone could not turn discoverable on")
	}

	// While on, the details must keep allowing it.
	noPhone := details("23_plus")
	noPhone["contact"] = map[string]string{}
	w.refused(t, a, "PUT", "/api/profile", noPhone, 422, "phone_required")
	w.refused(t, a, "PUT", "/api/profile", details("16_17"), 422, "consent_required")
	if p := w.get(t, a); *p.AgeBand != "23_plus" || p.Contact.Phone == "" || !p.Discoverable {
		t.Errorf("a refused save changed the profile: %+v", p)
	}

	if p := decode[own](t, w.call(t, a, "PUT", "/api/profile/discoverable", on(false), 200)); p.Discoverable {
		t.Error("turning discoverable off failed")
	}
}

// TestUnder18NeedsGuardianConsent is the slice's main acceptance check (ADR 0005).
func TestUnder18NeedsGuardianConsent(t *testing.T) {
	w := newWorld(t)
	for _, band := range []string{"13_15", "16_17"} {
		t.Run(band, func(t *testing.T) {
			a := w.athlete(t)
			w.call(t, a, "PUT", "/api/profile", details(band), 200)
			if !w.get(t, a).ConsentNeeded {
				t.Error("consent_needed is false for an under-18 band")
			}
			w.refused(t, a, "PUT", "/api/profile/discoverable", on(true), 422, "consent_required")
			if w.get(t, a).Discoverable {
				t.Fatal("under 18 without consent became discoverable")
			}

			const path = "/api/profile/guardian-consent"
			w.refused(t, a, "POST", path, map[string]any{"agreed": false, "guardian_email": "parent@example.com"}, 422, "not_agreed")
			w.refused(t, a, "POST", path, map[string]any{"agreed": true, "guardian_email": "parent"}, 422, "bad_guardian_email")
			w.refused(t, a, "POST", path, map[string]any{"agreed": true, "guardian_email": strings.ToUpper(a.id.Email)}, 422, "guardian_is_you")
			p := decode[own](t, w.call(t, a, "POST", path, map[string]any{"agreed": true, "guardian_email": "parent@example.com"}, 200))
			if p.Consent == nil || p.Consent.GuardianEmail != "parent@example.com" {
				t.Fatalf("consent = %+v", p.Consent)
			}
			if p.Discoverable {
				t.Error("recording consent turned discoverable on by itself")
			}
			if p = decode[own](t, w.call(t, a, "PUT", "/api/profile/discoverable", on(true), 200)); !p.Discoverable {
				t.Fatal("with consent, discoverable did not turn on")
			}

			// Withdrawing consent turns discoverable off in the same step.
			p = decode[own](t, w.call(t, a, "DELETE", path, nil, 200))
			if p.Consent != nil || p.Discoverable {
				t.Errorf("after withdraw: consent=%v discoverable=%v", p.Consent, p.Discoverable)
			}
		})
	}

	t.Run("consent needs a saved profile", func(t *testing.T) {
		a := w.athlete(t)
		w.refused(t, a, "POST", "/api/profile/guardian-consent", map[string]any{"agreed": true, "guardian_email": "p@example.com"}, 409, "save_first")
	})

	t.Run("adult keeps discoverable when consent is withdrawn", func(t *testing.T) {
		a := w.athlete(t)
		w.call(t, a, "PUT", "/api/profile", details("18_22"), 200)
		w.call(t, a, "POST", "/api/profile/guardian-consent", map[string]any{"agreed": true, "guardian_email": "p@example.com"}, 200)
		w.call(t, a, "PUT", "/api/profile/discoverable", on(true), 200)
		if p := decode[own](t, w.call(t, a, "DELETE", "/api/profile/guardian-consent", nil, 200)); !p.Discoverable {
			t.Error("an adult lost discoverable when consent was withdrawn")
		}
	})
}

// TestConsentAndDiscoverableDoNotRace runs "turn on" and "withdraw consent"
// at the same time. Both lock the profile row first, so the end state never
// has an under-18 athlete discoverable without consent.
func TestConsentAndDiscoverableDoNotRace(t *testing.T) {
	w := newWorld(t)
	a := w.athlete(t)
	w.call(t, a, "PUT", "/api/profile", details("16_17"), 200)
	for i := range 25 {
		w.call(t, a, "PUT", "/api/profile/discoverable", on(false), 200)
		w.call(t, a, "POST", "/api/profile/guardian-consent", map[string]any{"agreed": true, "guardian_email": "p@example.com"}, 200)
		var wg sync.WaitGroup
		for _, req := range []struct {
			method, path string
			body         any
		}{
			{"PUT", "/api/profile/discoverable", on(true)},
			{"DELETE", "/api/profile/guardian-consent", nil},
		} {
			wg.Go(func() {
				res := w.Do(t, a.c, req.method, req.path, mustJSON(t, req.body), a.me.CSRFToken)
				_ = res.Body.Close()
			})
		}
		wg.Wait()
		p, err := w.DB.Queries.GetOwnProfile(context.Background(), a.uuid)
		if err != nil {
			t.Fatal(err)
		}
		_, cerr := w.DB.Queries.GetGuardianConsent(context.Background(), a.uuid)
		if p.Discoverable && cerr != nil {
			t.Fatalf("round %d: discoverable without guardian consent", i)
		}
	}
}

// uploadedKeyFrames makes an analysis with n key frames for the athlete,
// marked uploaded (and one pending), straight in the database.
func (w *world) uploadedKeyFrames(t *testing.T, a athlete, n int) (uploaded []string, pending string) {
	t.Helper()
	ctx := context.Background()
	q := w.DB.Queries
	an, err := q.CreateAnalysis(ctx, store.CreateAnalysisParams{UserID: a.uuid, Fps: 30, FrameCount: 60, PoseSequence: []byte("TBP1 test")})
	if err != nil {
		t.Fatal(err)
	}
	for i := range n + 1 {
		k, err := q.CreateKeyFrame(ctx, store.CreateKeyFrameParams{AnalysisID: an.ID, FrameIndex: int32(i), ObjectPath: fmt.Sprintf("analyses/%s/%d.jpg", an.ID.String(), i)})
		if err != nil {
			t.Fatal(err)
		}
		if i == n {
			pending = k.ID.String()
			break
		}
		if err := q.SetKeyFrameState(ctx, store.SetKeyFrameStateParams{ID: k.ID, State: store.KeyFrameStateUploaded, ByteSize: pgtype.Int4{Int32: 4000, Valid: true}}); err != nil {
			t.Fatal(err)
		}
		uploaded = append(uploaded, k.ID.String())
	}
	return uploaded, pending
}

func TestKeyFramesAreTheAthletesOwn(t *testing.T) {
	w := newWorld(t)
	a, b := w.athlete(t), w.athlete(t)
	mine, pending := w.uploadedKeyFrames(t, a, 7)
	theirs, _ := w.uploadedKeyFrames(t, b, 1)

	if w.blobs {
		if p := w.get(t, a); len(p.Choices) != 7 || p.Choices[0].URL == "" {
			t.Errorf("choices = %+v, want 7 uploaded key frames with URLs", p.Choices)
		}
	}

	body := details("18_22")
	for name, ids := range map[string][]string{
		"someone else's": {mine[0], theirs[0]},
		"pending":        {pending},
		"twice":          {mine[0], mine[0]},
		"not a uuid":     {"x"},
		"made up":        {"00000000-0000-0000-0000-000000000000"},
		"seven":          mine,
	} {
		t.Run(name, func(t *testing.T) {
			body["key_frame_ids"] = ids
			w.refused(t, a, "PUT", "/api/profile", body, 422, "bad_key_frames")
		})
	}
	body["key_frame_ids"] = []string{mine[3], mine[1]}
	if p := decode[own](t, w.call(t, a, "PUT", "/api/profile", body, 200)); strings.Join(p.KeyFrameIDs, ",") != mine[3]+","+mine[1] {
		t.Errorf("key frames = %v, want [%s %s] in that order", p.KeyFrameIDs, mine[3], mine[1])
	}
	if w.blobs {
		v := decode[profile.CoachView](t, w.call(t, a, "GET", "/api/profile/preview", nil, 200))
		if len(v.KeyFrames) != 2 || !strings.Contains(v.KeyFrames[0].URL, "3.jpg") {
			t.Errorf("preview key frames = %+v", v.KeyFrames)
		}
	}
}

// TestCoachFacingResponseHasNoPrivateDetail fills every private field with
// a marker, then checks the coach-facing response (the preview, built with
// profile.CoachView) for each marker.
func TestCoachFacingResponseHasNoPrivateDetail(t *testing.T) {
	w := newWorld(t)
	a := w.athlete(t)
	w.refused(t, a, "GET", "/api/profile/preview", nil, 409, "save_first")

	body := details("16_17")
	body["display_name"] = "Public Name"
	body["bio"] = "Public bio"
	body["contact"] = map[string]string{"email": "secret-contact@example.com", "phone": "+91 99999 11111", "note": "secret-note-xyz"}
	w.call(t, a, "PUT", "/api/profile", body, 200)
	w.call(t, a, "POST", "/api/profile/guardian-consent", map[string]any{"agreed": true, "guardian_email": "secret-guardian@example.com"}, 200)
	w.call(t, a, "PUT", "/api/profile/discoverable", on(true), 200)

	res := w.call(t, a, "GET", "/api/profile/preview", nil, 200)
	raw, err := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	got := string(raw)
	for _, secret := range []string{"secret-contact", "919999911111", "secret-note", "secret-guardian", a.id.Email, a.id.Sub, "@"} {
		if strings.Contains(got, secret) {
			t.Errorf("coach-facing response contains %q: %s", secret, got)
		}
	}
	var v profile.CoachView
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	if v.DisplayName != "Public Name" || v.Bio != "Public bio" || v.AgeBand.Name != "16-17" || v.Region.Name != "Delhi" || *v.Handedness != "right" || v.AthleteID != a.me.User.ID {
		t.Errorf("preview = %s", got)
	}

	// The Go value a coach-facing handler gets is the same.
	direct, err := w.svc.CoachView(context.Background(), a.uuid)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(direct); strings.Contains(string(b), "secret") || strings.Contains(string(b), "@") {
		t.Errorf("CoachView = %s", b)
	}
}

// TestOwnProfileOnly: each athlete sees and changes only their own profile,
// and the routes refuse coaches, admins, signed-out callers and requests
// without the CSRF token.
func TestOwnProfileOnly(t *testing.T) {
	w := newWorld(t)
	a, b := w.athlete(t), w.athlete(t)
	body := details("18_22")
	body["display_name"] = "Athlete A"
	w.call(t, a, "PUT", "/api/profile", body, 200)
	if p := w.get(t, b); p.Saved || p.DisplayName == "Athlete A" {
		t.Errorf("athlete B sees %+v", p)
	}

	routes := []struct{ method, path, body string }{
		{"GET", "/api/profile", ""},
		{"PUT", "/api/profile", mustJSON(t, body)},
		{"PUT", "/api/profile/discoverable", `{"discoverable":true}`},
		{"POST", "/api/profile/guardian-consent", `{"agreed":true,"guardian_email":"p@example.com"}`},
		{"DELETE", "/api/profile/guardian-consent", ""},
		{"GET", "/api/profile/preview", ""},
		{"DELETE", "/api/profile", ""},
	}
	for _, role := range []auth.Role{auth.RoleCoach, auth.RoleAdmin, auth.RoleNone} {
		c, me := w.As(t, role)
		for _, rt := range routes {
			res := w.Do(t, c, rt.method, rt.path, rt.body, me.CSRFToken)
			_ = res.Body.Close()
			if res.StatusCode != http.StatusForbidden {
				t.Errorf("%s %s as %q = %d, want 403", rt.method, rt.path, role, res.StatusCode)
			}
		}
	}
	for _, rt := range routes {
		res := w.Do(t, w.Client(t), rt.method, rt.path, rt.body, "")
		_ = res.Body.Close()
		if res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s %s signed out = %d, want 401", rt.method, rt.path, res.StatusCode)
		}
		if rt.method == "GET" {
			continue
		}
		res = w.Do(t, a.c, rt.method, rt.path, rt.body, "") // no CSRF token
		r := decode[refusal](t, res)
		if res.StatusCode != http.StatusForbidden || r.Error != "csrf" {
			t.Errorf("%s %s without CSRF = %d %q, want 403 csrf", rt.method, rt.path, res.StatusCode, r.Error)
		}
	}
	if p := w.get(t, a); !p.Saved || p.Discoverable || p.Consent != nil {
		t.Errorf("a refused request changed the profile: %+v", p)
	}
}

// TestDeleteProfile: the athlete removes the card, the contact details, the
// key frame picks and the guardian consent; the analyses stay, and another
// athlete's profile is not touched.
func TestDeleteProfile(t *testing.T) {
	w := newWorld(t)
	a, b := w.athlete(t), w.athlete(t)
	frames, _ := w.uploadedKeyFrames(t, a, 2)
	body := details("16_17")
	body["key_frame_ids"] = frames
	w.call(t, a, "PUT", "/api/profile", body, 200)
	w.call(t, a, "POST", "/api/profile/guardian-consent", map[string]any{"agreed": true, "guardian_email": "p@example.com"}, 200)
	w.call(t, a, "PUT", "/api/profile/discoverable", on(true), 200)
	w.call(t, b, "PUT", "/api/profile", details("18_22"), 200)

	p := decode[own](t, w.call(t, a, "DELETE", "/api/profile", nil, 200))
	if p.Saved || p.Discoverable || p.Consent != nil || p.AgeBand != nil || p.Contact.Phone != "" || len(p.KeyFrameIDs) != 0 {
		t.Errorf("after delete: %+v", p)
	}
	if p.DisplayName != a.id.Name {
		t.Errorf("after delete the name is %q, want the Google suggestion %q", p.DisplayName, a.id.Name)
	}
	ctx := context.Background()
	if _, err := w.DB.Queries.GetGuardianConsent(ctx, a.uuid); err == nil {
		t.Error("guardian consent is still stored")
	}
	if ids, err := w.DB.Queries.ListProfileKeyFrameIDs(ctx, a.uuid); err != nil || len(ids) != 0 {
		t.Errorf("key frame picks left: %v %v", ids, err)
	}
	if _, err := w.svc.CoachView(ctx, a.uuid); !errors.Is(err, profile.ErrNoProfile) {
		t.Errorf("coach view after delete: err = %v, want ErrNoProfile", err)
	}
	if n, err := w.DB.Queries.CountOwnUploadedKeyFrames(ctx, store.CountOwnUploadedKeyFramesParams{UserID: a.uuid, Ids: mustUUIDs(t, frames)}); err != nil || n != 2 {
		t.Errorf("the analysis key frames must stay: %d %v", n, err)
	}
	w.refused(t, a, "GET", "/api/profile/preview", nil, 409, "save_first")
	if !w.get(t, b).Saved {
		t.Error("athlete B's profile was deleted too")
	}
	// A second delete is harmless.
	w.call(t, a, "DELETE", "/api/profile", nil, 200)
}

func mustUUIDs(t *testing.T, ids []string) []pgtype.UUID {
	t.Helper()
	out := make([]pgtype.UUID, len(ids))
	for i, id := range ids {
		if err := out[i].Scan(id); err != nil {
			t.Fatal(err)
		}
	}
	return out
}
