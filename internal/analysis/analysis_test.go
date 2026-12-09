package analysis_test

import (
	"bytes"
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
	"time"

	"github.com/v1d1tt/talent-bridge/internal/analysis"
	"github.com/v1d1tt/talent-bridge/internal/auth"
	"github.com/v1d1tt/talent-bridge/internal/auth/authtest"
	"github.com/v1d1tt/talent-bridge/internal/blob"
	"github.com/v1d1tt/talent-bridge/internal/coach"
	"github.com/v1d1tt/talent-bridge/internal/reference"
	"github.com/v1d1tt/talent-bridge/internal/server"
)

type upProbe struct{}

func (upProbe) Probe(context.Context) (int64, error) { return 1, nil }

// world is the app with a database, the fake Google and (when
// TEST_BLOB_URL is set, else the test skips) Azurite for key frames.
type world struct {
	*authtest.Env
	svc  *analysis.Service
	refs *reference.Service
	// coach is the coach agent service; a test may replace it before its
	// first request (the handler is built then).
	coach *coach.Service
}

func newWorld(t *testing.T, withBlobs bool) *world {
	t.Helper()
	var store *blob.Store
	if withBlobs {
		u := os.Getenv("TEST_BLOB_URL")
		if u == "" {
			t.Skip("TEST_BLOB_URL is not set")
		}
		cfg := blob.Config{AccountURL: u, Container: "t-" + strings.ToLower(rand.Text()[:12]), AccountKey: blob.AzuriteKey}
		if err := blob.SetupDev(context.Background(), cfg, []string{"https://localhost"}); err != nil {
			t.Fatal(err)
		}
		var err error
		if store, err = blob.New(cfg); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	w := &world{}
	// The analysis service needs the database, which authtest.New opens, so
	// the app's handler is built per request (a test may swap w.coach).
	w.Env = authtest.New(t, func(s *auth.Service) http.Handler {
		return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			server.New(server.Config{StaticDir: dir, Probe: upProbe{}, Version: "test", Auth: s, Analyses: w.svc, References: w.refs, Coach: w.coach}).ServeHTTP(rw, r)
		})
	})
	w.refs = reference.New(w.DB)
	w.svc = analysis.New(w.DB, store, w.refs)
	w.coach = coach.NewService(w.DB, &coach.Coach{})
	// Only an offered shot + view can be saved (ADR 0010): every test world
	// has the fast bowling side-on gate open.
	w.openFastBowlingGate(t)
	return w
}

// frames builds n frames of a person standing still, every landmark seen.
func frames(n int) [][][]float64 {
	out := make([][][]float64, n)
	for f := range out {
		fr := make([][]float64, 33)
		for l := range fr {
			fr[l] = []float64{0.4 + 0.001*float64(f), 0.1 + 0.02*float64(l), 0.95, 0.01 * float64(l%7), -0.6 + 0.04*float64(l), 0.02}
		}
		out[f] = fr
	}
	return out
}

type body struct {
	Shot         string `json:"shot"`
	Handedness   string `json:"handedness"`
	PoseSequence any    `json:"pose_sequence"`
}

// goodBody is a fast bowling side-on clip that scores: Hardik Pandya's
// reference action (his own reference is left out as a near-duplicate, so
// it scores against the other two). As a map, so a test can change it.
func goodBody(t *testing.T) body {
	t.Helper()
	var seq map[string]any
	if err := json.Unmarshal([]byte(mustJSON(t, refSeq(t, refFiles[1].file))), &seq); err != nil {
		t.Fatal(err)
	}
	return body{Shot: "fast_bowling", Handedness: "right", PoseSequence: seq}
}

// stillBody is a person standing still: a clip with no shot in it.
func stillBody() body {
	return body{Shot: "fast_bowling", Handedness: "right",
		PoseSequence: map[string]any{"fps": 30, "width": 1280, "height": 720, "frames": frames(60)}}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type created struct {
	ID        string `json:"id"`
	KeyFrames []struct {
		FrameIndex int       `json:"frame_index"`
		UploadURL  string    `json:"upload_url"`
		ExpiresAt  time.Time `json:"expires_at"`
	} `json:"key_frames"`
}

type result struct {
	ID           string `json:"id"`
	FPS          float64
	FrameCount   int     `json:"frame_count"`
	Duration     float64 `json:"duration_s"`
	Score        *int    `json:"score"`
	PoseSequence struct {
		FPS    float64       `json:"fps"`
		Width  int           `json:"width"`
		Height int           `json:"height"`
		Frames [][][]float64 `json:"frames"`
	} `json:"pose_sequence"`
	KeyFrames []struct {
		FrameIndex int    `json:"frame_index"`
		State      string `json:"state"`
		URL        string `json:"url"`
	} `json:"key_frames"`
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

func putJPEG(t *testing.T, u string, b []byte) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPut, u, bytes.NewReader(b))
	req.Header.Set("x-ms-blob-type", "BlockBlob")
	req.Header.Set("Content-Type", "image/jpeg")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("PUT key frame = %d", res.StatusCode)
	}
}

var jpeg = append([]byte{0xFF, 0xD8, 0xFF, 0xDB}, bytes.Repeat([]byte{7}, 2000)...)

func TestCreateCheckAndGetAnalysis(t *testing.T) {
	w := newWorld(t, true)
	c, me := w.As(t, auth.RoleAthlete)

	res := w.Do(t, c, http.MethodPost, "/api/analyses", mustJSON(t, goodBody(t)), me.CSRFToken)
	if res.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("POST /api/analyses = %d %s, want 201", res.StatusCode, b)
	}
	cr := decode[created](t, res)
	if len(cr.KeyFrames) != 3 || cr.KeyFrames[0].UploadURL == "" {
		t.Fatalf("key frames = %+v, want 3 with upload URLs", cr.KeyFrames)
	}

	// Before any upload: all pending, no read URLs.
	got := decode[result](t, w.Do(t, c, http.MethodGet, "/api/analyses/"+cr.ID, "", ""))
	for _, k := range got.KeyFrames {
		if k.State != "pending" || k.URL != "" {
			t.Errorf("before upload: key frame %+v, want pending with no URL", k)
		}
	}

	putJPEG(t, cr.KeyFrames[0].UploadURL, jpeg)                                      // good
	putJPEG(t, cr.KeyFrames[1].UploadURL, []byte("<html><script>x</script></html>")) // not a JPEG
	// The third is never uploaded.

	res = w.Do(t, c, http.MethodPost, "/api/analyses/"+cr.ID+"/key-frames/check", "", me.CSRFToken)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("check = %d, want 200", res.StatusCode)
	}
	got = decode[result](t, res)
	want := []string{"uploaded", "rejected", "pending"}
	for i, k := range got.KeyFrames {
		if k.State != want[i] {
			t.Errorf("key frame %d state = %q, want %q", k.FrameIndex, k.State, want[i])
		}
		if (k.URL != "") != (want[i] == "uploaded") {
			t.Errorf("key frame %d url = %q; only uploaded ones get a read URL", k.FrameIndex, k.URL)
		}
	}
	// The read URL serves the JPEG; the rejected blob is gone.
	r2, err := http.Get(got.KeyFrames[0].URL)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r2.Body)
	_ = r2.Body.Close()
	if r2.StatusCode != 200 || !bytes.Equal(b, jpeg) {
		t.Errorf("read URL = %d (%d bytes), want the JPEG", r2.StatusCode, len(b))
	}

	sent := refSeq(t, refFiles[1].file)
	n := len(sent.Frames)
	got = decode[result](t, w.Do(t, c, http.MethodGet, "/api/analyses/"+cr.ID, "", ""))
	if got.FrameCount != n || got.FPS != sent.FPS || got.Score == nil {
		t.Errorf("analysis = %d frames, %v fps, score %v; want %d, %v and a score", got.FrameCount, got.FPS, got.Score, n, sent.FPS)
	}
	if len(got.PoseSequence.Frames) != n || got.PoseSequence.Width != sent.Width || len(got.PoseSequence.Frames[n-1]) != 33 {
		t.Fatalf("pose sequence came back with %d frames, width %d", len(got.PoseSequence.Frames), got.PoseSequence.Width)
	}
	if v, want := got.PoseSequence.Frames[n-1][32][1], sent.Frames[n-1][32][1]; v < want-0.001 || v > want+0.001 {
		t.Errorf("last frame landmark 32 y = %v, want %v", v, want)
	}
}

func TestOnlyTheOwnerCanSeeAnAnalysis(t *testing.T) {
	w := newWorld(t, true)
	owner, me := w.As(t, auth.RoleAthlete)
	cr := decode[created](t, w.Do(t, owner, http.MethodPost, "/api/analyses", mustJSON(t, goodBody(t)), me.CSRFToken))
	other, otherMe := w.As(t, auth.RoleAthlete)
	coach, coachMe := w.As(t, auth.RoleCoach)
	admin, adminMe := w.As(t, auth.RoleAdmin)

	for _, tc := range []struct {
		name   string
		c      *http.Client
		csrf   string
		method string
		path   string
		want   int
	}{
		{"owner reads", owner, "", "GET", "/api/analyses/" + cr.ID, 200},
		{"another athlete reads", other, "", "GET", "/api/analyses/" + cr.ID, 404},
		{"another athlete checks key frames", other, otherMe.CSRFToken, "POST", "/api/analyses/" + cr.ID + "/key-frames/check", 404},
		{"coach reads", coach, "", "GET", "/api/analyses/" + cr.ID, 403},
		{"admin reads", admin, "", "GET", "/api/analyses/" + cr.ID, 403},
		{"signed out reads", w.Client(t), "", "GET", "/api/analyses/" + cr.ID, 401},
		{"coach creates", coach, coachMe.CSRFToken, "POST", "/api/analyses", 403},
		{"admin creates", admin, adminMe.CSRFToken, "POST", "/api/analyses", 403},
		{"not a uuid", owner, "", "GET", "/api/analyses/not-a-uuid", 404},
		{"unknown id", owner, "", "GET", "/api/analyses/00000000-0000-4000-8000-000000000000", 404},
		{"create without CSRF token", owner, "", "POST", "/api/analyses", 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := ""
			if tc.method == "POST" && strings.HasSuffix(tc.path, "/analyses") {
				b = mustJSON(t, goodBody(t))
			}
			res := w.Do(t, tc.c, tc.method, tc.path, b, tc.csrf)
			_ = res.Body.Close()
			if res.StatusCode != tc.want {
				t.Errorf("%s %s = %d, want %d", tc.method, tc.path, res.StatusCode, tc.want)
			}
		})
	}
}

// The HTTP side of every refusal: status, error code and a message. The
// pose package's own table tests cover each shape rule in detail.
func TestCreateRefusesBadRequests(t *testing.T) {
	w := newWorld(t, true)
	w.svc.CreatePerMinute = 1000 // this table sends many bad clips on purpose
	c, me := w.As(t, auth.RoleAthlete)

	withPose := func(change func(map[string]any)) string {
		b := goodBody(t)
		p := b.PoseSequence.(map[string]any)
		change(p)
		return mustJSON(t, b)
	}
	broken := func(f, l int, row []float64) func(map[string]any) {
		return func(p map[string]any) {
			fr := frames(60)
			if row == nil {
				fr[f] = fr[f][:l]
			} else {
				fr[f][l] = row
			}
			p["frames"] = fr
		}
	}
	tests := []struct {
		name string
		body string
		code int
		err  string
	}{
		{"not JSON", "{frames", 400, "bad_json"},
		{"unknown field", `{"pose_sequence":{},"video":"AAAA"}`, 400, "bad_json"},
		{"no pose sequence", `{"shot":"fast_bowling"}`, 422, "too_few_frames"},
		{"14 frames", withPose(func(p map[string]any) { p["frames"] = frames(14) }), 422, "too_few_frames"},
		{"601 frames", withPose(func(p map[string]any) { p["fps"] = 60; p["frames"] = frames(601) }), 422, "too_many_frames"},
		{"fps 10", withPose(func(p map[string]any) { p["fps"] = 10 }), 422, "fps_out_of_range"},
		{"fps 120", withPose(func(p map[string]any) { p["fps"] = 120 }), 422, "fps_out_of_range"},
		{"0.5 s", withPose(func(p map[string]any) { p["fps"] = 60; p["frames"] = frames(30) }), 422, "clip_too_short"},
		{"11 s", withPose(func(p map[string]any) { p["fps"] = 15; p["frames"] = frames(165) }), 422, "clip_too_long"},
		{"no width", withPose(func(p map[string]any) { delete(p, "width") }), 422, "bad_video_size"},
		{"32 landmarks", withPose(broken(5, 32, nil)), 422, "wrong_landmark_count"},
		{"4 values", withPose(broken(5, 3, []float64{0.5, 0.5, 1, 0})), 422, "wrong_value_count"},
		{"x is 9", withPose(broken(5, 3, []float64{9, 0.5, 1, 0, 0, 0})), 422, "value_out_of_range"},
		{"world z is 40 m", withPose(broken(5, 3, []float64{0.5, 0.5, 1, 0, 0, 40})), 422, "value_out_of_range"},
		{"nobody in the clip", withPose(func(p map[string]any) {
			fr := frames(60)
			for f := range fr {
				for l := range fr[f] {
					fr[f][l] = []float64{0, 0, 0, 0, 0, 0}
				}
			}
			p["frames"] = fr
		}), 422, "person_not_found"},
		// The key frames are the phases the server finds; the browser cannot pick them.
		{"key frames sent", `{"shot":"fast_bowling","handedness":"right","pose_sequence":{},"key_frames":[{"frame_index":1}]}`, 400, "bad_json"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res := w.Do(t, c, http.MethodPost, "/api/analyses", tc.body, me.CSRFToken)
			e := decode[struct{ Error, Message string }](t, res)
			if res.StatusCode != tc.code || e.Error != tc.err {
				t.Errorf("= %d %q (%s), want %d %q", res.StatusCode, e.Error, e.Message, tc.code, tc.err)
			}
			if tc.code == 422 && e.Message == "" {
				t.Errorf("422 %q has no message", e.Error)
			}
		})
	}

	t.Run("body over 4 MiB", func(t *testing.T) {
		big := `{"pose_sequence":{"fps":30,"frames":[` + strings.Repeat(`[[0.1,0.1,1,0,0,0]],`, 230000) + `[]]}}`
		res := w.Do(t, c, http.MethodPost, "/api/analyses", big, me.CSRFToken)
		_ = res.Body.Close()
		if res.StatusCode != http.StatusRequestEntityTooLarge {
			t.Errorf("= %d, want 413", res.StatusCode)
		}
	})
}

func TestDailyLimit(t *testing.T) {
	w := newWorld(t, false)
	w.svc.DailyLimit = 2
	c, me := w.As(t, auth.RoleAthlete)
	for i, want := range []int{201, 201, 429} {
		res := w.Do(t, c, http.MethodPost, "/api/analyses", mustJSON(t, goodBody(t)), me.CSRFToken)
		_ = res.Body.Close()
		if res.StatusCode != want {
			t.Errorf("analysis %d = %d, want %d", i+1, res.StatusCode, want)
		}
	}
}

// Saving scores the clip, so one athlete may ask only CreatePerMinute times a
// minute, and the refusal comes before the body is read.
func TestCreateIsRateLimitedPerAthlete(t *testing.T) {
	w := newWorld(t, false)
	w.svc.CreatePerMinute = 2
	c, me := w.As(t, auth.RoleAthlete)
	other, otherMe := w.As(t, auth.RoleAthlete)
	for i, want := range []int{201, 201, 429} {
		res := w.Do(t, c, http.MethodPost, "/api/analyses", mustJSON(t, goodBody(t)), me.CSRFToken)
		b, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != want {
			t.Errorf("save %d = %d, want %d", i+1, res.StatusCode, want)
		}
		if want == 429 && !strings.Contains(string(b), "save_limit") {
			t.Errorf("over the limit = %s, want the code save_limit", b)
		}
	}
	// A body that would be refused as bad JSON still gets the 429 first.
	res := w.Do(t, c, http.MethodPost, "/api/analyses", "not json", me.CSRFToken)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusTooManyRequests {
		t.Errorf("bad body over the limit = %d, want 429", res.StatusCode)
	}
	// Another athlete has a limit of their own.
	res = w.Do(t, other, http.MethodPost, "/api/analyses", mustJSON(t, goodBody(t)), otherMe.CSRFToken)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		t.Errorf("another athlete's save = %d, want 201", res.StatusCode)
	}
}

// An athlete who has used the day's saves is refused before the clip is
// read or scored: a body that is not valid JSON gets daily_limit, not 400.
func TestDailyLimitRefusesBeforeTheBodyIsRead(t *testing.T) {
	w := newWorld(t, false)
	w.svc.DailyLimit = 1
	c, me := w.As(t, auth.RoleAthlete)
	res := w.Do(t, c, http.MethodPost, "/api/analyses", mustJSON(t, goodBody(t)), me.CSRFToken)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("first save = %d, want 201", res.StatusCode)
	}
	res = w.Do(t, c, http.MethodPost, "/api/analyses", "not json", me.CSRFToken)
	b, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusTooManyRequests || !strings.Contains(string(b), "daily_limit") {
		t.Errorf("bad body at the daily limit = %d %s, want 429 daily_limit", res.StatusCode, b)
	}
}

// Review finding R2: deleting an analysis must not give a save back.
// Otherwise save, coach (paid model runs), delete, repeat has no limit.
func TestDailyLimitCountsDeletedAnalyses(t *testing.T) {
	w := newWorld(t, false)
	w.svc.DailyLimit = 2
	c, me := w.As(t, auth.RoleAthlete)
	for i := range 2 {
		res := w.Do(t, c, http.MethodPost, "/api/analyses", mustJSON(t, goodBody(t)), me.CSRFToken)
		if res.StatusCode != 201 {
			t.Fatalf("analysis %d = %d, want 201", i+1, res.StatusCode)
		}
		cr := decode[created](t, res)
		del := w.Do(t, c, http.MethodDelete, "/api/analyses/"+cr.ID, "", me.CSRFToken)
		_ = del.Body.Close()
		if del.StatusCode != http.StatusNoContent {
			t.Fatalf("delete %d = %d, want 204", i+1, del.StatusCode)
		}
	}
	res := w.Do(t, c, http.MethodPost, "/api/analyses", mustJSON(t, goodBody(t)), me.CSRFToken)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusTooManyRequests {
		t.Errorf("third save after two deletes = %d, want 429", res.StatusCode)
	}
}

// Review finding R2: saves sent at the same time must not pass the limit
// together (the count and the insert run under one per-athlete lock).
func TestDailyLimitHoldsForParallelSaves(t *testing.T) {
	w := newWorld(t, false)
	w.svc.DailyLimit = 2
	c, me := w.As(t, auth.RoleAthlete)
	body := mustJSON(t, goodBody(t))
	codes := make(chan int, 6)
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			res := w.Do(t, c, http.MethodPost, "/api/analyses", body, me.CSRFToken)
			_ = res.Body.Close()
			codes <- res.StatusCode
		})
	}
	wg.Wait()
	close(codes)
	saved := 0
	for code := range codes {
		if code == 201 {
			saved++
		}
	}
	if saved != 2 {
		t.Errorf("%d of 6 parallel saves passed, want exactly 2", saved)
	}
}

func TestWithoutBlobStorageKeyFramesAreOff(t *testing.T) {
	w := newWorld(t, false)
	c, me := w.As(t, auth.RoleAthlete)
	res := w.Do(t, c, http.MethodPost, "/api/analyses", mustJSON(t, goodBody(t)), me.CSRFToken)
	if res.StatusCode != 201 {
		t.Fatalf("= %d, want 201", res.StatusCode)
	}
	cr := decode[created](t, res)
	if len(cr.KeyFrames) != 0 {
		t.Errorf("key frames = %v, want none when storage is off", cr.KeyFrames)
	}
	got := decode[result](t, w.Do(t, c, http.MethodGet, fmt.Sprintf("/api/analyses/%s", cr.ID), "", ""))
	if got.FrameCount == 0 || got.Score == nil || len(got.KeyFrames) != 0 {
		t.Errorf("GET = %d frames, %d key frames", got.FrameCount, len(got.KeyFrames))
	}
}

func TestCheckRejectsTooLargeOrTooSmallKeyFrames(t *testing.T) {
	w := newWorld(t, true)
	c, me := w.As(t, auth.RoleAthlete)
	cr := decode[created](t, w.Do(t, c, http.MethodPost, "/api/analyses", mustJSON(t, goodBody(t)), me.CSRFToken))
	putJPEG(t, cr.KeyFrames[0].UploadURL, append([]byte{0xFF, 0xD8, 0xFF}, make([]byte, analysis.MaxKeyFrameBytes)...))
	putJPEG(t, cr.KeyFrames[1].UploadURL, []byte{0xFF, 0xD8, 0xFF, 0xD9})
	got := decode[result](t, w.Do(t, c, http.MethodPost, "/api/analyses/"+cr.ID+"/key-frames/check", "", me.CSRFToken))
	for _, k := range got.KeyFrames[:2] {
		if k.State != "rejected" || k.URL != "" {
			t.Errorf("key frame %d = %q %q, want rejected with no URL", k.FrameIndex, k.State, k.URL)
		}
	}
}

// After the upload window closes, the sweep settles every key frame once:
// a good JPEG that nobody checked becomes uploaded, a missing one is
// rejected, and junk is deleted, even junk uploaded again after a
// rejection (the upload URL still worked until it expired).
func TestSweepSettlesKeyFramesAfterTheUploadWindow(t *testing.T) {
	w := newWorld(t, true)
	c, me := w.As(t, auth.RoleAthlete)
	ctx := context.Background()
	// Settle what earlier runs on this shared database left behind (an
	// interrupted e2e run leaves pending key frames), so the check below
	// sees only this test's frames.
	if _, err := w.svc.Sweep(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	cr := decode[created](t, w.Do(t, c, http.MethodPost, "/api/analyses", mustJSON(t, goodBody(t)), me.CSRFToken))

	putJPEG(t, cr.KeyFrames[0].UploadURL, []byte("junk, not a picture, long enough to pass the size floor......................................................"))
	res := w.Do(t, c, http.MethodPost, "/api/analyses/"+cr.ID+"/key-frames/check", "", me.CSRFToken)
	_ = res.Body.Close()
	putJPEG(t, cr.KeyFrames[0].UploadURL, []byte("junk again")) // allowed: the blob was deleted, the URL is still valid
	putJPEG(t, cr.KeyFrames[1].UploadURL, jpeg)                 // good, but the browser never asked for a check
	// frame 2: never uploaded

	// Before the window closes, the sweep leaves everything alone.
	if n, err := w.svc.Sweep(ctx, time.Now()); err != nil || n != 0 {
		t.Fatalf("Sweep inside the window = %d, %v; want 0, nil", n, err)
	}
	// The test database is shared, so key frames of earlier tests are settled too.
	n, err := w.svc.Sweep(ctx, time.Now().Add(blob.UploadTTL+time.Minute))
	if err != nil || n < 3 {
		t.Fatalf("Sweep after the window = %d, %v; want at least 3, nil", n, err)
	}
	got := decode[result](t, w.Do(t, c, http.MethodGet, "/api/analyses/"+cr.ID, "", ""))
	want := []string{"rejected", "uploaded", "rejected"}
	for i, k := range got.KeyFrames {
		if k.State != want[i] {
			t.Errorf("key frame %d = %q, want %q", k.FrameIndex, k.State, want[i])
		}
	}
	if _, err := w.svc.BlobsForTest().Inspect(ctx, fmt.Sprintf("analyses/%s/%d.jpg", cr.ID, cr.KeyFrames[0].FrameIndex)); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("re-uploaded junk is still there (Inspect = %v)", err)
	}
	// A second sweep finds nothing left to do.
	if n, err := w.svc.Sweep(ctx, time.Now().Add(blob.UploadTTL+time.Minute)); err != nil || n != 0 {
		t.Errorf("second Sweep = %d, %v; want 0, nil", n, err)
	}
}

// TestDeleteAnalysis: only the owner can delete; the key frame pictures go
// from Blob Storage and the rows from the database; while an upload URL
// still works the delete waits (409).
func TestDeleteAnalysis(t *testing.T) {
	w := newWorld(t, true)
	c, me := w.As(t, auth.RoleAthlete)
	other, otherMe := w.As(t, auth.RoleAthlete)
	ctx := context.Background()

	cr := decode[created](t, w.Do(t, c, http.MethodPost, "/api/analyses", mustJSON(t, goodBody(t)), me.CSRFToken))
	for _, k := range cr.KeyFrames {
		putJPEG(t, k.UploadURL, jpeg)
	}
	res := w.Do(t, c, http.MethodPost, "/api/analyses/"+cr.ID+"/key-frames/check", "", me.CSRFToken)
	_ = res.Body.Close()
	path := "/api/analyses/" + cr.ID

	// Someone else's id and a request without the CSRF token change nothing.
	for _, tc := range []struct {
		name   string
		c      *http.Client
		csrf   string
		status int
	}{
		{"another athlete", other, otherMe.CSRFToken, http.StatusNotFound},
		{"no CSRF token", c, "", http.StatusForbidden},
	} {
		res := w.Do(t, tc.c, http.MethodDelete, path, "", tc.csrf)
		_ = res.Body.Close()
		if res.StatusCode != tc.status {
			t.Errorf("%s: DELETE = %d, want %d", tc.name, res.StatusCode, tc.status)
		}
	}
	if res := w.Do(t, c, http.MethodGet, path, "", ""); res.StatusCode != http.StatusOK {
		t.Fatalf("after refused deletes: GET = %d, want 200", res.StatusCode)
	} else {
		_ = res.Body.Close()
	}

	res = w.Do(t, c, http.MethodDelete, path, "", me.CSRFToken)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("owner DELETE = %d, want 204", res.StatusCode)
	}
	res = w.Do(t, c, http.MethodGet, path, "", "")
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("GET after delete = %d, want 404", res.StatusCode)
	}
	for _, k := range cr.KeyFrames {
		p := fmt.Sprintf("analyses/%s/%d.jpg", cr.ID, k.FrameIndex)
		if _, err := w.svc.BlobsForTest().Inspect(ctx, p); !errors.Is(err, blob.ErrNotFound) {
			t.Errorf("picture %s is still in Blob Storage (Inspect = %v)", p, err)
		}
	}
	res = w.Do(t, c, http.MethodDelete, path, "", me.CSRFToken)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("second DELETE = %d, want 404", res.StatusCode)
	}

	// An upload URL that still works blocks the delete; after the window closes
	// (the sweep settles the key frame) the delete goes through.
	cr = decode[created](t, w.Do(t, c, http.MethodPost, "/api/analyses", mustJSON(t, goodBody(t)), me.CSRFToken))
	putJPEG(t, cr.KeyFrames[0].UploadURL, jpeg)
	path = "/api/analyses/" + cr.ID
	res = w.Do(t, c, http.MethodDelete, path, "", me.CSRFToken)
	if res.StatusCode != http.StatusConflict || !strings.Contains(string(mustRead(t, res)), `"uploading"`) {
		t.Fatalf("DELETE during the upload window = %d, want 409 uploading", res.StatusCode)
	}
	if _, err := w.svc.Sweep(ctx, time.Now().Add(blob.UploadTTL+time.Minute)); err != nil {
		t.Fatal(err)
	}
	// The sweep settled the pending key frames, so no upload URL is waited for.
	res = w.Do(t, c, http.MethodDelete, path, "", me.CSRFToken)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		t.Errorf("DELETE after the sweep = %d, want 204", res.StatusCode)
	}
	if _, err := w.svc.BlobsForTest().Inspect(ctx, "analyses/"+cr.ID+"/10.jpg"); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("the uploaded picture is still there (Inspect = %v)", err)
	}
}

func mustRead(t *testing.T, res *http.Response) []byte {
	t.Helper()
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
