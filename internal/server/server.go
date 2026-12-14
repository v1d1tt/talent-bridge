// Package server builds the HTTP handler: the JSON API under /api/ and the
// built Solid files for every other path.
package server

import (
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/v1d1tt/talent-bridge/internal/analysis"
	"github.com/v1d1tt/talent-bridge/internal/auth"
	"github.com/v1d1tt/talent-bridge/internal/coach"
	"github.com/v1d1tt/talent-bridge/internal/health"
	"github.com/v1d1tt/talent-bridge/internal/history"
	"github.com/v1d1tt/talent-bridge/internal/moderation"
	"github.com/v1d1tt/talent-bridge/internal/profile"
	"github.com/v1d1tt/talent-bridge/internal/reference"
	"github.com/v1d1tt/talent-bridge/internal/scouting"
)

// Config is what the handler needs.
type Config struct {
	StaticDir string            // the Vite build output (web/dist)
	Probe     health.Probe      // the database check
	Version   string            // git commit of this build
	Auth      *auth.Service     // sign-in and access checks; nil means sign-in is off
	Analyses  *analysis.Service // nil means no database: the analysis routes answer 503
	// References is the admin's reference register; nil means no database (503).
	References *reference.Service
	// Profiles is the athletes' own profiles; nil means no database (503).
	Profiles *profile.Service
	// Coach is the coach agent; nil means no database (503).
	Coach *coach.Service
	// History is the athletes' own history pages; nil means no database (503).
	History *history.Service
	// Scouting is the coach's scouting list and the contact requests; nil
	// means no database (503).
	Scouting *scouting.Service
	// Moderation is reports and the admin's hide and ban; nil means no
	// database (503).
	Moderation *moderation.Service
	// BlobOrigin is the Azure Blob Storage origin (https://<account>.blob.core.windows.net)
	// the page uploads key frames to and loads them from; empty when key frames are off.
	BlobOrigin string
}

// Route is one entry of the server's route table. Every route has an access
// rule; the zero rule denies everyone (deny by default).
type Route struct {
	Pattern string // method + path, as for http.ServeMux
	Access  auth.Access
	Handler http.HandlerFunc
}

// Routes is the route table: the only place that says who may call what.
// The route x role test (server_test.go) fails when a route here has no row.
func Routes(cfg Config) []Route {
	a, an, ref, pr, co, hi, sc, mo := cfg.Auth, cfg.Analyses, cfg.References, cfg.Profiles, cfg.Coach, cfg.History, cfg.Scouting, cfg.Moderation
	athlete := auth.Roles(auth.RoleAthlete)
	coach := auth.Roles(auth.RoleCoach)
	admin := auth.Roles(auth.RoleAdmin)
	return []Route{
		{"GET /api/health", auth.Public, health.Handler(cfg.Probe, cfg.Version).ServeHTTP},
		{"GET /auth/google/start", auth.Public, a.Start},
		{"GET " + auth.CallbackPath, auth.Public, a.Callback},
		{"POST /auth/signout", auth.SignedIn, a.SignOut},
		{"GET /api/me", auth.Optional, a.Me},
		{"POST /api/me/role", auth.SignedIn, a.ChooseRole},
		// Analyses belong to athletes. Get and the key frame check also check
		// the owner: another athlete's id answers 404.
		// Shot detection stores nothing; the athlete then saves the shot they confirmed.
		{"POST /api/analyses/detect", athlete, an.Detect},
		{"POST /api/analyses", athlete, an.Create},
		{"GET /api/analyses/{id}", athlete, an.Get},
		{"POST /api/analyses/{id}/key-frames/check", athlete, an.CheckKeyFrames},
		// The coach agent's note and drill plan for the athlete's own scored analysis.
		{"POST /api/analyses/{id}/coach", athlete, co.Coach},
		{"DELETE /api/analyses/{id}", athlete, an.Delete},
		// The athlete's own history. Like the profile, no route takes a user
		// id: every query reads the signed-in athlete's sessions only.
		{"GET /api/history", athlete, hi.Shots},
		{"GET /api/history/compare", athlete, hi.Compare},
		{"GET /api/history/sessions", athlete, hi.Sessions},
		{"GET /api/history/trend", athlete, hi.Trend},
		// The shot list, with the shot + views that are scored (shot gates).
		{"GET /api/shots", auth.Roles(auth.RoleAthlete, auth.RoleCoach, auth.RoleAdmin), ref.Shots},
		// The athlete's own profile. No route takes a user id: each works on
		// the signed-in athlete's own profile only.
		{"GET /api/profile", athlete, pr.Get},
		{"PUT /api/profile", athlete, pr.Save},
		{"PUT /api/profile/discoverable", athlete, pr.SetDiscoverable},
		{"POST /api/profile/guardian-consent", athlete, pr.GiveConsent},
		{"DELETE /api/profile/guardian-consent", athlete, pr.WithdrawConsent},
		{"GET /api/profile/preview", athlete, pr.Preview},
		{"DELETE /api/profile", athlete, pr.Delete},
		// The scouting list: coaches only (ADR 0005). Athletes, admins and
		// signed-out visitors are refused.
		{"GET /api/scouting", coach, sc.List},
		// Contact requests. Each route is one side's: the coach sends,
		// lists and withdraws; the athlete lists, accepts and declines.
		// Another user's request id answers 404.
		{"POST /api/contact-requests", coach, sc.Send},
		{"GET /api/contact-requests/sent", coach, sc.Sent},
		{"POST /api/contact-requests/{id}/withdraw", coach, sc.Withdraw},
		{"GET /api/contact-requests/inbox", athlete, sc.Inbox},
		{"POST /api/contact-requests/{id}/accept", athlete, sc.Accept},
		{"POST /api/contact-requests/{id}/decline", athlete, sc.Decline},
		// Reports: any signed-in user, about a target they can see (a coach:
		// an athlete's profile; an athlete: a coach or a request they got).
		{"POST /api/reports", auth.SignedIn, mo.Report},
		// The admin's report queue, hide and ban, and the audit log.
		{"GET /api/admin/reports", admin, mo.Queue},
		{"POST /api/admin/reports/{id}/dismiss", admin, mo.Dismiss},
		{"POST /api/admin/reports/{id}/hide", admin, mo.Hide},
		{"POST /api/admin/reports/{id}/ban", admin, mo.Ban},
		{"GET /api/admin/moderation", admin, mo.Register},
		{"POST /api/admin/users/{id}/unhide", admin, mo.Unhide},
		{"POST /api/admin/users/{id}/unban", admin, mo.Unban},
		// The admin's reference register and shot gates.
		{"POST /api/admin/references", admin, ref.Create},
		{"GET /api/admin/references", admin, ref.List},
		{"GET /api/admin/references/{id}", admin, ref.Get},
		{"DELETE /api/admin/references/{id}", admin, ref.Remove},
		{"GET /api/admin/shot-gates", admin, ref.Gates},
	}
}

// New returns the app's root handler. Routing uses the Go standard library
// (method + path patterns, Go 1.22+); see docs/learning/01.md for why not chi.
func New(cfg Config) http.Handler {
	if cfg.Auth == nil {
		cfg.Auth = auth.Disabled()
	}
	if cfg.Analyses == nil {
		cfg.Analyses = analysis.Disabled()
	}
	if cfg.References == nil {
		cfg.References = reference.Disabled()
	}
	if cfg.Profiles == nil {
		cfg.Profiles = profile.Disabled()
	}
	if cfg.Coach == nil {
		cfg.Coach = coach.DisabledService()
	}
	if cfg.History == nil {
		cfg.History = history.Disabled()
	}
	if cfg.Scouting == nil {
		cfg.Scouting = scouting.Disabled()
	}
	if cfg.Moderation == nil {
		cfg.Moderation = moderation.Disabled()
	}
	mux := http.NewServeMux()
	paths := map[string]map[string]bool{} // path -> its methods
	for _, rt := range Routes(cfg) {
		mux.Handle(rt.Pattern, cfg.Auth.Guard(rt.Access, rt.Handler))
		m, p, _ := strings.Cut(rt.Pattern, " ")
		if paths[p] == nil {
			paths[p] = map[string]bool{}
		}
		paths[p][m] = true
	}
	// The catch-alls below would answer other methods on a known path with
	// 404, so each known path names its wrong methods explicitly. Each is
	// registered with its method: a method-less pattern for
	// /api/analyses/detect would clash with GET /api/analyses/{id}.
	wrong := jsonError(http.StatusMethodNotAllowed, "method_not_allowed")
	for p, used := range paths {
		for _, m := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions, http.MethodConnect, http.MethodTrace} {
			if !used[m] {
				mux.HandleFunc(m+" "+p, wrong)
			}
		}
	}
	mux.HandleFunc("/api/", jsonError(http.StatusNotFound, "not_found"))
	mux.HandleFunc("/auth/", jsonError(http.StatusNotFound, "not_found"))
	mux.Handle("/", spa(cfg.StaticDir))
	return securityHeaders(mux, contentSecurityPolicy(cfg.BlobOrigin))
}

func jsonError(code int, msg string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = w.Write([]byte(`{"error":"` + msg + `"}` + "\n"))
	}
}

// spa serves files from dir. A path with no file extension that does not
// exist is a client-side route, so it gets index.html. A missing file with
// an extension (a stale asset) is a real 404.
func spa(dir string) http.Handler {
	files := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := path.Clean("/" + r.URL.Path)
		_, err := os.Stat(filepath.Join(dir, filepath.FromSlash(clean)))
		switch {
		case err == nil && clean != "/":
			if strings.HasPrefix(clean, "/assets/") || strings.HasPrefix(clean, "/mediapipe/") {
				// Vite puts a content hash in every asset name, and the MediaPipe
				// files sit under their version number, so they never change.
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			if servePrecompressed(w, r, dir, clean) {
				return
			}
			files.ServeHTTP(w, r)
		case clean == "/" || (errors.Is(err, fs.ErrNotExist) && path.Ext(clean) == ""):
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFile(w, r, filepath.Join(dir, pageFile(dir, clean)))
		default:
			http.NotFound(w, r)
		}
	})
}

// publicPages have their own HTML, made at build time (web/scripts/pages.mjs):
// a title, a description and real text for search bots and link previews.
var publicPages = map[string]string{"/": "home.html", "/signin": "signin.html", "/settings": "settings.html"}

// pageFile is the HTML for a page: its own if it is public and was built,
// else the app shell.
func pageFile(dir, clean string) string {
	if name, ok := publicPages[clean]; ok {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return name
		}
	}
	return "index.html"
}

// servePrecompressed serves name.gz, made at build time, to a browser that
// accepts gzip. It reports whether it did.
func servePrecompressed(w http.ResponseWriter, r *http.Request, dir, name string) bool {
	gz := filepath.Join(dir, filepath.FromSlash(name)+".gz")
	if _, err := os.Stat(gz); err != nil {
		return false
	}
	w.Header().Add("Vary", "Accept-Encoding")
	if !acceptsGzip(r.Header.Get("Accept-Encoding")) {
		return false
	}
	f, err := os.Open(gz)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return false
	}
	if ct := mime.TypeByExtension(path.Ext(name)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Content-Encoding", "gzip")
	http.ServeContent(w, r, name, st.ModTime(), f)
	return true
}

func acceptsGzip(header string) bool {
	for part := range strings.SplitSeq(header, ",") {
		coding, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if strings.EqualFold(strings.TrimSpace(coding), "gzip") && strings.ReplaceAll(params, " ", "") != "q=0" {
			return true
		}
	}
	return false
}

// contentSecurityPolicy allows only this origin, plus Blob Storage for the
// key frames (PUT from the page, <img> on the result page). The pose model
// runs as WebAssembly, which needs 'wasm-unsafe-eval' (it allows compiling
// WebAssembly, not JavaScript eval). Fonts are the system's own.
func contentSecurityPolicy(blobOrigin string) string {
	blob := ""
	if blobOrigin != "" {
		blob = " " + blobOrigin
	}
	return "default-src 'self'; img-src 'self' data: blob:" + blob + "; style-src 'self'; " +
		"script-src 'self' 'wasm-unsafe-eval'; connect-src 'self'" + blob + "; media-src 'self' blob:; " +
		"font-src 'self'; object-src 'none'; base-uri 'self'; " +
		"form-action 'self'; frame-ancestors 'none'"
}

func securityHeaders(next http.Handler, csp string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("X-Frame-Options", "DENY")
		// Browsers ignore HSTS on plain-HTTP responses, so this is safe on localhost.
		h.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
		next.ServeHTTP(w, r)
	})
}
