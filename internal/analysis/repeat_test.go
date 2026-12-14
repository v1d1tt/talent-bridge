package analysis_test

import (
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/v1d1tt/talent-bridge/internal/auth"
)

// save sends POST /api/analyses with an Idempotency-Key, as the page does.
func (w *world) save(t *testing.T, c *http.Client, csrf, key, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, w.App.URL+"/api/analyses", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(auth.CSRFHeader, csrf)
	req.Header.Set("Idempotency-Key", key)
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

const saveKey = "6f2a1c9e-1111-4222-8333-444455556666"

// A reply lost on a bad network makes the page send the same save again. It
// must answer with the analysis already saved, also when that save was the
// last one the day allows.
func TestARepeatedSaveMakesOneAnalysis(t *testing.T) {
	w := newWorld(t, true)
	w.svc.DailyLimit = 1
	c, me := w.As(t, auth.RoleAthlete)
	body := mustJSON(t, goodBody(t))

	res := w.save(t, c, me.CSRFToken, saveKey, body)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("first save = %d, want 201", res.StatusCode)
	}
	first := decode[created](t, res)
	res = w.save(t, c, me.CSRFToken, saveKey, body)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("the same save again = %d, want 201", res.StatusCode)
	}
	again := decode[created](t, res)
	if again.ID != first.ID {
		t.Errorf("second id %s, want %s", again.ID, first.ID)
	}
	if len(again.KeyFrames) != len(first.KeyFrames) || again.KeyFrames[0].UploadURL == "" {
		t.Errorf("repeat gives %d upload URLs, want %d", len(again.KeyFrames), len(first.KeyFrames))
	}
	if n := w.analysesOf(t, me.User.ID); n != 1 {
		t.Errorf("%d analyses, want 1", n)
	}

	// Another athlete's same key is their own save.
	other, otherMe := w.As(t, auth.RoleAthlete)
	res = w.save(t, other, otherMe.CSRFToken, saveKey, body)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("another athlete, same key = %d, want 201", res.StatusCode)
	}
	if got := decode[created](t, res); got.ID == first.ID {
		t.Error("another athlete got this athlete's analysis")
	}
}

func TestTheSameSaveSentAtOnceMakesOneAnalysis(t *testing.T) {
	w := newWorld(t, false)
	c, me := w.As(t, auth.RoleAthlete)
	body := mustJSON(t, goodBody(t))
	ids := make([]string, 4)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Go(func() {
			res := w.save(t, c, me.CSRFToken, saveKey, body)
			if res.StatusCode != http.StatusCreated {
				t.Errorf("save = %d, want 201", res.StatusCode)
				_ = res.Body.Close()
				return
			}
			ids[i] = decode[created](t, res).ID
		})
	}
	wg.Wait()
	for _, id := range ids {
		if id != ids[0] {
			t.Errorf("ids differ: %v", ids)
			break
		}
	}
	if n := w.analysesOf(t, me.User.ID); n != 1 {
		t.Errorf("%d analyses, want 1", n)
	}
}

func TestABadIdempotencyKeyIsRefused(t *testing.T) {
	w := newWorld(t, false)
	c, me := w.As(t, auth.RoleAthlete)
	res := w.save(t, c, me.CSRFToken, "not-a-uuid", mustJSON(t, goodBody(t)))
	_ = res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Errorf("save = %d, want 400", res.StatusCode)
	}
}
