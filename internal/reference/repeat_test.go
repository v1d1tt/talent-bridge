package reference_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/v1d1tt/talent-bridge/internal/auth"
)

// A lost reply makes the admin press Save again. One reference only: a
// duplicate would count toward the shot gate.
func TestARepeatedReferenceIsStoredOnce(t *testing.T) {
	w := newWorld(t)
	c, me := w.As(t, auth.RoleAdmin)
	before := w.gateOf(t, c, "cut", "side_on")
	body := mustJSON(t, goodBody(t, "cut"))
	add := func() string {
		req, err := http.NewRequest(http.MethodPost, w.App.URL+"/api/admin/references", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(auth.CSRFHeader, me.CSRFToken)
		req.Header.Set("Idempotency-Key", "0b0b0b0b-1111-4222-8333-444455556666")
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != http.StatusCreated {
			t.Fatalf("add = %d, want 201", res.StatusCode)
		}
		return decode[struct {
			ID string `json:"id"`
		}](t, res).ID
	}
	first, again := add(), add()
	if first != again {
		t.Errorf("second id %s, want %s", again, first)
	}
	if got := w.gateOf(t, c, "cut", "side_on").References; got != before.References+1 {
		t.Errorf("references %d -> %d, want +1", before.References, got)
	}
}
