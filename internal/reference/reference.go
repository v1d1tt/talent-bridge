// Package reference stores pro references and serves the admin's
// reference register and shot gates (PRD 3.11, GLOSSARY "Reference").
//
//	POST /api/admin/references        admin: tags + pose sequence -> new reference
//	GET  /api/admin/references        admin: the register (no pose sequences)
//	GET  /api/admin/references/{id}   admin: one reference with its pose sequence
//	DELETE /api/admin/references/{id} admin: remove a reference, then retest its gate
//	GET  /api/admin/shot-gates        admin: reference count per shot + view, leave-one-pro-out result
//	GET  /api/shots                   any role: the shot list, with the scored views
//
// The admin page makes the pose sequence with the same browser code as an
// athlete's analysis (ADR 0001). The clip never reaches the server, and no
// key frame of a pro clip is stored: pro footage is not ours to keep.
package reference

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/v1d1tt/talent-bridge/internal/auth"
	"github.com/v1d1tt/talent-bridge/internal/database"
	"github.com/v1d1tt/talent-bridge/internal/httpjson"
	"github.com/v1d1tt/talent-bridge/internal/pose"
	"github.com/v1d1tt/talent-bridge/internal/scoring"
	"github.com/v1d1tt/talent-bridge/internal/store"
)

// Limits.
const (
	MaxBodyBytes  = 4 << 20 // same as an analysis: 600 frames of landmarks
	MaxPlayer     = 80
	MaxSource     = 500
	MinReferences = 3 // the shot gate needs 3+ browser references (GLOSSARY "Shot gate")
)

// Service holds the database.
type Service struct {
	db *database.DB
}

// New returns the service.
func New(db *database.DB) *Service { return &Service{db: db} }

// Disabled answers 503 on every route: the server has no database.
func Disabled() *Service { return &Service{} }

// Input is one new reference.
type Input struct {
	Shot       string // shot code, for example "fast_bowling"
	View       string // side_on | front_on
	Player     string
	Handedness string // right | left
	Source     string // a URL or a note on where the clip came from
	Origin     store.ReferenceOrigin
	Sequence   pose.Sequence
	CreatedBy  pgtype.UUID
	// SaveKey marks one save: sent again, it adds nothing. Not Valid: none.
	SaveKey pgtype.UUID
}

// InputError is a reference the service refuses. Reason is a stable code
// for the page; Message is plain English.
type InputError struct{ Reason, Message string }

func (e *InputError) Error() string { return e.Reason + ": " + e.Message }

func refuse(reason, format string, a ...any) *InputError {
	return &InputError{Reason: reason, Message: fmt.Sprintf(format, a...)}
}

// check validates the tags and the pose sequence. It trims the player and
// the source in place.
func (in *Input) check() error {
	in.Player = strings.TrimSpace(in.Player)
	in.Source = strings.TrimSpace(in.Source)
	switch {
	case in.View != string(store.ClipViewSideOn) && in.View != string(store.ClipViewFrontOn):
		return refuse("bad_view", "The view must be side_on or front_on.")
	case in.Handedness != string(store.HandednessRight) && in.Handedness != string(store.HandednessLeft):
		return refuse("bad_handedness", "Handedness must be right or left.")
	case !plainText(in.Player, MaxPlayer):
		return refuse("bad_player", "Give the player's name: 1 to %d characters, on one line.", MaxPlayer)
	case !plainText(in.Source, MaxSource):
		return refuse("bad_source", "Give the source (a URL or a note): 1 to %d characters, on one line.", MaxSource)
	}
	if err := pose.Validate(in.Sequence); err != nil {
		var pe *pose.Error
		if errors.As(err, &pe) {
			return refuse(pe.Reason, "%s", pe.Message)
		}
		return err
	}
	if sh, ok := scoring.ShotByCode(in.Shot); ok && in.Origin == store.ReferenceOriginBrowser {
		return scorable(sh, in.Sequence, scoring.Handedness(in.Handedness), in.View)
	}
	return nil
}

// scorable refuses a reference that the scoring cannot measure: a view
// other than its tag, or no phases found with its shot's rules. One such
// reference would make the leave-one-pro-out test fail for its whole set.
func scorable(sh scoring.Shot, s pose.Sequence, hand scoring.Handedness, view string) error {
	c, err := scoring.Prepare(s, hand)
	if err == nil && string(c.View) != view {
		return refuse("view_mismatch", "This clip looks %s, but it is tagged %s. Check the view tag, or use a clip filmed %s.",
			strings.ReplaceAll(string(c.View), "_", "-"), strings.ReplaceAll(view, "_", "-"), strings.ReplaceAll(view, "_", "-"))
	}
	if err == nil {
		_, err = sh.FindPhases(c)
	}
	var rj *scoring.Rejection
	if errors.As(err, &rj) {
		return refuse(rj.Reason, "%s", rj.Message)
	}
	return err
}

// Set loads the reference set of a shot + view (browser references only)
// for scoring.
func (s *Service) Set(ctx context.Context, shot, view string) (scoring.Set, error) {
	if s.db == nil {
		return scoring.Set{}, ErrUnavailable
	}
	sh, ok := scoring.ShotByCode(shot)
	if !ok {
		return scoring.Set{}, fmt.Errorf("reference: no rules for shot %q", shot)
	}
	rows, err := s.db.Queries.ListReferenceSet(ctx, store.ListReferenceSetParams{Code: shot, View: store.ClipView(view)})
	if err != nil {
		return scoring.Set{}, err
	}
	set := scoring.Set{Shot: sh, View: scoring.View(view), Refs: make([]scoring.Reference, 0, len(rows))}
	for _, r := range rows {
		seq, err := pose.Decode(r.PoseSequence)
		if err != nil {
			return scoring.Set{}, fmt.Errorf("reference %s: %w", r.ID.String(), err)
		}
		set.Refs = append(set.Refs, scoring.Reference{ID: r.ID.String(), Player: r.Player, Handedness: scoring.Handedness(r.Handedness), Seq: seq})
	}
	return set, nil
}

// OpenSets loads the reference sets of every shot + view whose gate is on:
// the sets shot detection chooses from.
func (s *Service) OpenSets(ctx context.Context) ([]scoring.Set, error) {
	if s.db == nil {
		return nil, ErrUnavailable
	}
	gates, err := s.db.Queries.ListShotGates(ctx)
	if err != nil {
		return nil, err
	}
	var sets []scoring.Set
	for _, g := range gates {
		if !g.Enabled {
			continue
		}
		set, err := s.Set(ctx, g.ShotCode, string(g.View))
		if err != nil {
			return nil, err
		}
		sets = append(sets, set)
	}
	return sets, nil
}

// RefreshGate runs the leave-one-pro-out test of one shot + view on the
// references in the database and stores the result in shot_gates: the gate
// is on only when the set passes with MinReferences or more. A set with
// fewer references is not tested: its gate stays off (the table's CHECK
// rule), and the register shows how many it still needs.
func (s *Service) RefreshGate(ctx context.Context, shot, view string) (passed bool, results []scoring.LOPO, err error) {
	set, err := s.Set(ctx, shot, view)
	if err != nil {
		return false, nil, err
	}
	if len(set.Refs) < MinReferences {
		return false, nil, nil
	}
	results, err = scoring.LeaveOneOut(set)
	if err != nil {
		slog.WarnContext(ctx, "reference: leave-one-pro-out could not run", "shot", shot, "view", view, "err", err)
	}
	passed = err == nil && scoring.GatePasses(results)
	if err := s.db.Queries.SetShotGateResult(ctx, store.SetShotGateResultParams{Passed: passed, ShotCode: shot, View: store.ClipView(view)}); err != nil {
		return false, nil, err
	}
	for _, r := range results {
		slog.InfoContext(ctx, "reference: leave-one-pro-out", "shot", shot, "view", view, "player", r.Player, "score", r.Score,
			"closest", r.ClosestPlayer, "faults", r.Faults)
	}
	slog.InfoContext(ctx, "reference: shot gate", "shot", shot, "view", view, "references", len(set.Refs), "passed", passed)
	return passed, results, nil
}

// RefreshGates reruns the test of every shot + view with enough
// references. The server runs it at start-up, so a change to the scoring
// code is checked against the live references.
func (s *Service) RefreshGates(ctx context.Context) error {
	gates, err := s.db.Queries.ListShotGates(ctx)
	if err != nil {
		return err
	}
	for _, g := range gates {
		if g.ReferenceCount < MinReferences {
			continue
		}
		if _, _, err := s.RefreshGate(ctx, g.ShotCode, string(g.View)); err != nil {
			return err
		}
	}
	return nil
}

// plainText is 1..max characters of valid UTF-8 with no control characters
// (no newlines, no NUL) and no text-direction controls (such as U+202E,
// which would make a name read backwards on screen).
func plainText(s string, max int) bool {
	n := utf8.RuneCountInString(s)
	if n < 1 || n > max || !utf8.ValidString(s) {
		return false
	}
	return !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) })
}

// ErrUnavailable means the server has no database.
var ErrUnavailable = errors.New("reference: no database")

// Add checks and stores a reference, and recounts its shot gate in the
// same transaction. added is false when an old CSV with the same source
// was imported before (the import may run twice).
func (s *Service) Add(ctx context.Context, in Input) (id string, added bool, err error) {
	if s.db == nil {
		return "", false, ErrUnavailable
	}
	if err := in.check(); err != nil {
		return "", false, err
	}
	shot, err := s.db.Queries.GetShotByCode(ctx, in.Shot)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, refuse("unknown_shot", "%q is not a shot in the list.", in.Shot)
	}
	if err != nil {
		return "", false, err
	}
	encoded, err := pose.Encode(in.Sequence)
	if err != nil {
		return "", false, err
	}
	view := store.ClipView(in.View)
	err = s.db.Tx(ctx, func(q *store.Queries) error {
		gate := store.LockShotGateParams{ShotID: shot.ID, View: view}
		if _, err := q.LockShotGate(ctx, gate); err != nil {
			return fmt.Errorf("lock shot gate: %w", err)
		}
		// The same save sent again, also at once: the lock above made it wait.
		if in.SaveKey.Valid {
			found, err := q.GetReferenceBySaveKey(ctx, store.GetReferenceBySaveKeyParams{CreatedBy: in.CreatedBy, SaveKey: in.SaveKey})
			if err == nil {
				id = found.String()
				return nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		row, err := q.CreateReference(ctx, store.CreateReferenceParams{
			ShotID: shot.ID, View: view, Player: in.Player, Handedness: store.Handedness(in.Handedness),
			Source: in.Source, Origin: in.Origin, Fps: float32(in.Sequence.FPS),
			FrameCount: int32(len(in.Sequence.Frames)), PoseSequence: encoded, CreatedBy: in.CreatedBy, SaveKey: in.SaveKey,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // an old CSV imported before
		}
		if err != nil {
			return err
		}
		id, added = row.ID.String(), true
		return q.RecountShotGate(ctx, store.RecountShotGateParams{ShotID: shot.ID, View: view})
	})
	return id, added, err
}

// createRequest is the body of POST /api/admin/references. Unknown fields
// are refused, so nothing else (a video, an image) can ride along.
type createRequest struct {
	Shot         string        `json:"shot"`
	View         string        `json:"view"`
	Player       string        `json:"player"`
	Handedness   string        `json:"handedness"`
	Source       string        `json:"source"`
	PoseSequence pose.Sequence `json:"pose_sequence"`
}

// Create serves POST /api/admin/references. Guard it with Roles(admin).
func (s *Service) Create(w http.ResponseWriter, r *http.Request) {
	if s.db == nil {
		httpjson.Error(w, http.StatusServiceUnavailable, "unavailable", "")
		return
	}
	sess, _ := auth.SessionFrom(r.Context())
	var uid pgtype.UUID
	if sess == nil || uid.Scan(sess.User.ID) != nil {
		httpjson.Error(w, http.StatusInternalServerError, "internal", "")
		return
	}
	var req createRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			httpjson.Error(w, http.StatusRequestEntityTooLarge, "too_large", fmt.Sprintf("The request is larger than %d MB.", MaxBodyBytes>>20))
			return
		}
		httpjson.Error(w, http.StatusBadRequest, "bad_json", "The request is not valid JSON for this endpoint.")
		return
	}
	key, ok := httpjson.SaveKey(r)
	if !ok {
		httpjson.Error(w, http.StatusBadRequest, "bad_key", "The Idempotency-Key header is not a UUID.")
		return
	}
	id, _, err := s.Add(r.Context(), Input{
		Shot: req.Shot, View: req.View, Player: req.Player, Handedness: req.Handedness, Source: req.Source,
		Origin: store.ReferenceOriginBrowser, Sequence: req.PoseSequence, CreatedBy: uid, SaveKey: key,
	})
	var ie *InputError
	switch {
	case errors.As(err, &ie):
		httpjson.Error(w, http.StatusUnprocessableEntity, ie.Reason, ie.Message)
		return
	case err != nil:
		internal(w, r, "add reference", err)
		return
	}
	slog.InfoContext(r.Context(), "reference: created", "admin", sess.User.ID, "reference", id,
		"shot", req.Shot, "view", req.View, "frames", len(req.PoseSequence.Frames))
	if id != "" {
		if _, _, err := s.RefreshGate(r.Context(), req.Shot, req.View); err != nil {
			// The reference is saved; the start-up run checks the gate again.
			slog.ErrorContext(r.Context(), "reference: refresh shot gate", "err", err)
		}
	}
	httpjson.Write(w, http.StatusCreated, map[string]string{"id": id})
}

type referenceJSON struct {
	ID           string         `json:"id"`
	Shot         string         `json:"shot"`
	ShotName     string         `json:"shot_name"`
	Discipline   string         `json:"discipline"`
	View         string         `json:"view"`
	Player       string         `json:"player"`
	Handedness   string         `json:"handedness"`
	Source       string         `json:"source"`
	Origin       string         `json:"origin"` // browser | legacy_csv
	FPS          float64        `json:"fps"`
	FrameCount   int            `json:"frame_count"`
	Duration     float64        `json:"duration_s"`
	CreatedAt    time.Time      `json:"created_at"`
	PoseSequence *pose.Sequence `json:"pose_sequence,omitempty"`
}

func duration(frames int32, fps float32) float64 {
	return math.Round(float64(frames)/float64(fps)*100) / 100
}

// List serves GET /api/admin/references: the reference register.
func (s *Service) List(w http.ResponseWriter, r *http.Request) {
	if s.db == nil {
		httpjson.Error(w, http.StatusServiceUnavailable, "unavailable", "")
		return
	}
	rows, err := s.db.Queries.ListReferences(r.Context())
	if err != nil {
		internal(w, r, "list references", err)
		return
	}
	out := make([]referenceJSON, 0, len(rows))
	for _, x := range rows {
		out = append(out, referenceJSON{
			ID: x.ID.String(), Shot: x.ShotCode, ShotName: x.ShotName, Discipline: string(x.Discipline),
			View: string(x.View), Player: x.Player, Handedness: string(x.Handedness), Source: x.Source,
			Origin: string(x.Origin), FPS: float64(x.Fps), FrameCount: int(x.FrameCount),
			Duration: duration(x.FrameCount, x.Fps), CreatedAt: x.CreatedAt.Time.UTC(),
		})
	}
	httpjson.Write(w, http.StatusOK, map[string]any{"references": out})
}

// Get serves GET /api/admin/references/{id}, with the pose sequence.
func (s *Service) Get(w http.ResponseWriter, r *http.Request) {
	if s.db == nil {
		httpjson.Error(w, http.StatusServiceUnavailable, "unavailable", "")
		return
	}
	var id pgtype.UUID
	if raw := r.PathValue("id"); len(raw) != 36 || id.Scan(raw) != nil {
		httpjson.Error(w, http.StatusNotFound, "not_found", "")
		return
	}
	x, err := s.db.Queries.GetReference(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		httpjson.Error(w, http.StatusNotFound, "not_found", "")
		return
	}
	if err != nil {
		internal(w, r, "get reference", err)
		return
	}
	seq, err := pose.Decode(x.PoseSequence)
	if err != nil {
		internal(w, r, "decode pose sequence", err)
		return
	}
	httpjson.Write(w, http.StatusOK, referenceJSON{
		ID: x.ID.String(), Shot: x.ShotCode, ShotName: x.ShotName, Discipline: string(x.Discipline),
		View: string(x.View), Player: x.Player, Handedness: string(x.Handedness), Source: x.Source,
		Origin: string(x.Origin), FPS: seq.FPS, FrameCount: int(x.FrameCount),
		Duration: duration(x.FrameCount, x.Fps), CreatedAt: x.CreatedAt.Time.UTC(), PoseSequence: &seq,
	})
}

// ErrNotFound means no reference has the id.
var ErrNotFound = errors.New("reference: not found")

// Delete removes a reference. In the same transaction its gate is closed
// and recounted: the set has changed, so the old leave-one-pro-out result
// no longer holds (and the table's CHECK refuses an open gate under 3
// references). The caller then runs RefreshGate to test the set again.
func (s *Service) Delete(ctx context.Context, id pgtype.UUID) (shot, view string, err error) {
	if s.db == nil {
		return "", "", ErrUnavailable
	}
	ref, err := s.db.Queries.GetReference(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrNotFound
	}
	if err != nil {
		return "", "", err
	}
	err = s.db.Tx(ctx, func(q *store.Queries) error {
		shotRow, err := q.GetShotByCode(ctx, ref.ShotCode)
		if err != nil {
			return err
		}
		gate := store.LockShotGateParams{ShotID: shotRow.ID, View: ref.View}
		if _, err := q.LockShotGate(ctx, gate); err != nil {
			return fmt.Errorf("lock shot gate: %w", err)
		}
		if _, err := q.DeleteReference(ctx, id); errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound // deleted by another request in the meantime
		} else if err != nil {
			return err
		}
		if err := q.CloseShotGate(ctx, store.CloseShotGateParams{ShotID: shotRow.ID, View: ref.View}); err != nil {
			return err
		}
		return q.RecountShotGate(ctx, store.RecountShotGateParams{ShotID: shotRow.ID, View: ref.View})
	})
	return ref.ShotCode, string(ref.View), err
}

// Remove serves DELETE /api/admin/references/{id}. Guard it with Roles(admin).
func (s *Service) Remove(w http.ResponseWriter, r *http.Request) {
	if s.db == nil {
		httpjson.Error(w, http.StatusServiceUnavailable, "unavailable", "")
		return
	}
	var id pgtype.UUID
	if raw := r.PathValue("id"); len(raw) != 36 || id.Scan(raw) != nil {
		httpjson.Error(w, http.StatusNotFound, "not_found", "")
		return
	}
	shot, view, err := s.Delete(r.Context(), id)
	if errors.Is(err, ErrNotFound) {
		httpjson.Error(w, http.StatusNotFound, "not_found", "")
		return
	}
	if err != nil {
		internal(w, r, "delete reference", err)
		return
	}
	sess, _ := auth.SessionFrom(r.Context())
	admin := ""
	if sess != nil {
		admin = sess.User.ID
	}
	slog.InfoContext(r.Context(), "reference: deleted", "admin", admin, "reference", r.PathValue("id"), "shot", shot, "view", view)
	if _, _, err := s.RefreshGate(r.Context(), shot, view); err != nil {
		// The reference is gone and the gate is closed; the start-up run tests it again.
		slog.ErrorContext(r.Context(), "reference: refresh shot gate", "err", err)
	}
	w.WriteHeader(http.StatusNoContent)
}

type gateJSON struct {
	Shot             string     `json:"shot"`
	ShotName         string     `json:"shot_name"`
	Discipline       string     `json:"discipline"`
	View             string     `json:"view"`
	References       int        `json:"references"`        // browser references: these count
	LegacyReferences int        `json:"legacy_references"` // old CSV references: shown, not counted
	LopoPassed       bool       `json:"lopo_passed"`
	LopoRunAt        *time.Time `json:"lopo_run_at"` // null until the test has run
	Enabled          bool       `json:"enabled"`
}

type shotJSON struct {
	Code       string          `json:"code"`
	Name       string          `json:"name"`
	Discipline string          `json:"discipline"`
	Scored     map[string]bool `json:"scored"` // view -> the gate is on: offered and scored
}

// Shots serves GET /api/shots: the shot list, with the views each shot is
// offered in (its gate is on). A shot + view that is not offered cannot be
// detected, saved or scored.
func (s *Service) Shots(w http.ResponseWriter, r *http.Request) {
	if s.db == nil {
		httpjson.Error(w, http.StatusServiceUnavailable, "unavailable", "")
		return
	}
	rows, err := s.db.Queries.ListShots(r.Context())
	if err != nil {
		internal(w, r, "list shots", err)
		return
	}
	out := make([]shotJSON, 0, len(rows))
	for _, x := range rows {
		out = append(out, shotJSON{Code: x.Code, Name: x.Name, Discipline: string(x.Discipline),
			Scored: map[string]bool{"side_on": x.SideOnScored, "front_on": x.FrontOnScored}})
	}
	httpjson.Write(w, http.StatusOK, out)
}

// Gates serves GET /api/admin/shot-gates: one row per shot + view.
func (s *Service) Gates(w http.ResponseWriter, r *http.Request) {
	if s.db == nil {
		httpjson.Error(w, http.StatusServiceUnavailable, "unavailable", "")
		return
	}
	rows, err := s.db.Queries.ListShotGates(r.Context())
	if err != nil {
		internal(w, r, "list shot gates", err)
		return
	}
	out := make([]gateJSON, 0, len(rows))
	for _, g := range rows {
		out = append(out, gateJSON{
			Shot: g.ShotCode, ShotName: g.ShotName, Discipline: string(g.Discipline), View: string(g.View),
			References: int(g.ReferenceCount), LegacyReferences: int(g.LegacyCount),
			LopoPassed: g.LopoPassed, Enabled: g.Enabled,
		})
		if g.LopoRunAt.Valid {
			t := g.LopoRunAt.Time.UTC()
			out[len(out)-1].LopoRunAt = &t
		}
	}
	httpjson.Write(w, http.StatusOK, map[string]any{"min_references": MinReferences, "gates": out})
}

func internal(w http.ResponseWriter, r *http.Request, what string, err error) {
	if errors.Is(err, context.Canceled) {
		return // the browser went away
	}
	slog.ErrorContext(r.Context(), "reference: "+what, "err", err)
	httpjson.Error(w, http.StatusInternalServerError, "internal", "")
}
