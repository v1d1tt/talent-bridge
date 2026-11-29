// Command export-references copies one reference set (shot + view) from the
// database into test fixtures, so the leave-one-pro-out test runs in CI with
// no database secret (docs/learning/05.md says why).
//
//	DATABASE_URL=... go run ./cmd/export-references [-shot fast_bowling] [-view side_on] [-out internal/scoring/testdata/refs]
//
// It writes <out>/<shot>-<view>/manifest.json (id, player, handedness, file)
// and one <id>.tbp per reference: the stored pose sequence (TBP1), byte for
// byte. Only browser references are exported (ADR 0008). The source of each
// clip stays in the database.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/v1d1tt/talent-bridge/internal/database"
	"github.com/v1d1tt/talent-bridge/internal/store"
)

// Entry is one line of manifest.json.
type Entry struct {
	ID         string `json:"id"`
	Player     string `json:"player"`
	Handedness string `json:"handedness"`
	File       string `json:"file"`
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "export-references:", err)
		os.Exit(1)
	}
}

func run() error {
	shot := flag.String("shot", "fast_bowling", "shot code")
	view := flag.String("view", "side_on", "view: side_on or front_on")
	out := flag.String("out", "internal/scoring/testdata/refs", "fixtures folder")
	flag.Parse()

	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return errors.New("set DATABASE_URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db, err := database.Open(ctx, url)
	if err != nil {
		return err
	}
	defer db.Close()

	rows, err := db.Queries.ListReferenceSet(ctx, store.ListReferenceSetParams{Code: *shot, View: store.ClipView(*view)})
	if err != nil {
		return err
	}
	dir := filepath.Join(*out, *shot+"-"+*view)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	manifest := make([]Entry, 0, len(rows))
	for _, r := range rows {
		e := Entry{ID: r.ID.String(), Player: r.Player, Handedness: string(r.Handedness), File: r.ID.String() + ".tbp"}
		if err := os.WriteFile(filepath.Join(dir, e.File), r.PoseSequence, 0o644); err != nil {
			return err
		}
		manifest = append(manifest, e)
	}
	b, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), append(b, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %d references to %s\n", len(rows), dir)
	return nil
}
