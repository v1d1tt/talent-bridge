package auth

import (
	"strings"
	"testing"
)

// Google's name is shown to other users, so control characters and
// text-direction controls (which can make text read backwards) are dropped.
func TestDisplayNameIsCleaned(t *testing.T) {
	for _, c := range []struct {
		name, email, want string
	}{
		{"Asha Rao", "asha@example.com", "Asha Rao"},
		{"  Asha Rao  ", "asha@example.com", "Asha Rao"},
		{"Asha\u202eoaR", "asha@example.com", "AshaoaR"},                    // right-to-left override
		{"\u2066Asha\u2069 Rao\u200f", "asha@example.com", "Asha Rao"},      // isolates and a mark
		{"Asha\x00\x07Rao", "asha@example.com", "AshaRao"},                  // control characters
		{"Asha\nRao\tSingh", "asha@example.com", "Asha Rao Singh"},          // line breaks become spaces
		{"\x1b[31mAsha", "asha@example.com", "[31mAsha"},                    // the escape byte goes
		{"bad\xffutf8", "asha@example.com", "badutf8"},                      // not valid UTF-8
		{"", "asha.rao@example.com", "asha.rao"},                            // no name: the email's first part
		{"\u202e\u202c", "asha@example.com", "asha"},                        // only controls: same
		{"", "\u202eevil@example.com", "evil"},                              // the email part is cleaned too
		{strings.Repeat("ä", 90), "a@example.com", strings.Repeat("ä", 80)}, // cut to 80 characters
	} {
		if got := displayName(idClaims{Name: c.name, Email: c.email}); got != c.want {
			t.Errorf("displayName(%q, %q) = %q, want %q", c.name, c.email, got, c.want)
		}
	}
}
