package profile

import (
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/v1d1tt/talent-bridge/internal/store"
)

// private matches field and JSON names that would carry a private detail.
var private = regexp.MustCompile(`(?i)mail|phone|contact|guardian|consent|note|google|sub`)

// jsonNames lists every JSON key a value of type t can produce, as dotted
// paths, walking into structs, pointers and slices.
func jsonNames(t reflect.Type, prefix string) []string {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil
	}
	var out []string
	for f := range t.Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "" {
			name = f.Name // no tag: encoding/json uses the Go name
		}
		if name == "-" {
			continue
		}
		out = append(out, prefix+name)
		out = append(out, jsonNames(f.Type, prefix+name+".")...)
	}
	return out
}

// TestCoachViewHasOnlyThePublicCard pins the coach-facing shape. Adding a
// field to CoachView fails here, so the change needs a conscious decision
// (and ADR 0005 says no contact detail may be one of them).
func TestCoachViewHasOnlyThePublicCard(t *testing.T) {
	got := jsonNames(reflect.TypeFor[CoachView](), "")
	want := []string{
		"athlete_id", "display_name",
		"age_band", "age_band.code", "age_band.name",
		"region", "region.code", "region.name",
		"handedness", "bio",
		"key_frames", "key_frames.url",
	}
	if !slices.Equal(got, want) {
		t.Errorf("CoachView JSON keys = %v\nwant %v", got, want)
	}
	for _, n := range got {
		if private.MatchString(n) {
			t.Errorf("CoachView has a private-looking key %q", n)
		}
	}
}

// TestCoachRowSelectsNoPrivateColumn checks the query row the coach view is
// built from: the private columns are not even read from the database.
func TestCoachRowSelectsNoPrivateColumn(t *testing.T) {
	typ := reflect.TypeFor[store.CoachProfilesRow]()
	for f := range typ.Fields() {
		if private.MatchString(f.Name) {
			t.Errorf("%s has a private field %s", typ.Name(), f.Name)
		}
	}
}

func TestPhoneAndEmailChecks(t *testing.T) {
	for in, want := range map[string]string{
		"+91 98765 43210":   "+919876543210",
		"098765-43210":      "09876543210",
		"(011) 2345.6789":   "01123456789",
		"+1 202 555 0143":   "+12025550143",
		"12345678":          "12345678",
		"1234567":           "",
		"+1234567890123456": "",
		"98765 43210 ext 2": "",
		"91+9876543210":     "",
	} {
		got, ok := normalPhone(in)
		if want == "" && ok || want != "" && (!ok || got != want) {
			t.Errorf("normalPhone(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for in, want := range map[string]bool{
		"a@example.com":                    true,
		"first.last@club.co.in":            true,
		"Name <a@example.com>":             false,
		"a@b@example.com":                  false,
		"not an email":                     false,
		"":                                 false,
		strings.Repeat("a", 250) + "@x.in": false,
		// Characters that would add a header or a query to a mailto: link.
		"a?cc=x@example.com":       false,
		"a&body=hi@example.com":    false,
		"a%0d%0aBcc@example.com":   false,
		"a#frag@example.com":       false,
		"a@example.com?subject=hi": false,
		"a.b+tag@example.com":      true,
		"o'brien@example.com":      true,
	} {
		if got := validEmail(in); got != want {
			t.Errorf("validEmail(%q) = %v, want %v", in, got, want)
		}
	}
}

// An age band the server does not know counts as under 18: the stricter rule.
func TestUnknownAgeBandIsUnder18(t *testing.T) {
	bands := []store.AgeBand{{Code: "18_22", Under18: false}, {Code: "16_17", Under18: true}}
	if under18(bands, "18_22") || !under18(bands, "16_17") || !under18(bands, "nope") {
		t.Error("under18 is wrong")
	}
}
