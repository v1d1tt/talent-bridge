package coach

import (
	"context"
	"os"
	"slices"
	"testing"

	"github.com/v1d1tt/talent-bridge/internal/database"
)

// The drill catalogue in the database (migrations 00008 and 00010) is the list the
// tests and the eval use (testdata/drills.json).
func TestDatabaseCatalogueMatchesTestdata(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	db, err := database.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Probe(ctx); err != nil { // runs the migrations
		t.Fatal(err)
	}
	got, err := LoadCatalogue(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	want := testCatalogue(t).Drills()
	if !slices.EqualFunc(got.Drills(), want, func(a, b Drill) bool {
		return a.Code == b.Code && a.Name == b.Name && a.Description == b.Description && a.Dose == b.Dose && a.Group == b.Group && slices.Equal(a.Fixes, b.Fixes)
	}) {
		t.Errorf("database catalogue:\n%+v\nwant testdata/drills.json:\n%+v", got.Drills(), want)
	}
}
