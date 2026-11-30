// Package analysis saves and serves analyses (sessions): the pose sequence
// the browser made from a clip, its score when the shot + view is scored
// (slice 5: fast bowling side-on), and its 2-3 key frames in Blob Storage.
//
// Scoring happens on save, on the server, and only there (ADR 0002): the
// request carries the pose sequence, the shot and the bowling arm, and any
// other field (a score, faults) is refused. Saving and scoring are one step
// because the phases pick the key frames, and the browser holds the video
// only while it saves (docs/learning/05.md).
//
//	POST /api/analyses                         athlete: check, score and store the pose sequence, get upload URLs
//	POST /api/analyses/{id}/key-frames/check   owner: check what the browser uploaded
//	GET  /api/analyses/{id}                    owner: the analysis, with read URLs for the key frames
//	DELETE /api/analyses/{id}                  owner: delete the analysis and its key frame pictures
package analysis

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/v1d1tt/talent-bridge/internal/auth"
	"github.com/v1d1tt/talent-bridge/internal/blob"
	"github.com/v1d1tt/talent-bridge/internal/coach"
	"github.com/v1d1tt/talent-bridge/internal/database"
	"github.com/v1d1tt/talent-bridge/internal/pose"
	"github.com/v1d1tt/talent-bridge/internal/reference"
	"github.com/v1d1tt/talent-bridge/internal/scoring"
	"github.com/v1d1tt/talent-bridge/internal/store"
)

// Limits on what one request and one athlete may do.
const (
	MaxBodyBytes      = 4 << 20   // 600 frames x 33 x 6 numbers is about 1.5 MB as JSON
	MinKeyFrames      = 2         // PRD: 2-3 key frames per session
	MaxKeyFrames      = 3         //
	MaxKeyFrameBytes  = 512 << 10 // a 640 px JPEG is about 30-80 KB
	MinKeyFrameBytes  = 100       // a smaller "JPEG" is not a picture
	DefaultDailyLimit = 30        // analyses per athlete per 24 hours (Neon has 1 GB)
)

// Service holds the database and the key frame store. A nil store means
// key frames are off; analyses are still saved.
type Service struct {
	db    *database.DB
	blobs *blob.Store
	refs  *reference.Service

	// DailyLimit is how many analyses one athlete may save per 24 hours.
	DailyLimit int
}

// New returns the service. blobs may be nil (no Blob Storage configured).
// refs gives the reference sets for scoring.
func New(db *database.DB, blobs *blob.Store, refs *reference.Service) *Service {
	return &Service{db: db, blobs: blobs, refs: refs, DailyLimit: DefaultDailyLimit}
}

// Disabled answers 503 on every route: the server has no database.
func Disabled() *Service { return &Service{} }

// KeyFramesOn reports whether Blob Storage is configured.
func (s *Service) KeyFramesOn() bool { return s.blobs != nil }

// createRequest is the body of POST /api/analyses. Unknown fields are
// refused, so nothing else (a video, an image) can ride along.
type createRequest struct {
	Shot         string        `json:"shot"`       // shot code, for example "fast_bowling"
	Handedness   string        `json:"handedness"` // right | left (the bowling arm)
	PoseSequence pose.Sequence `json:"pose_sequence"`
	KeyFrames    []struct {
		FrameIndex int `json:"frame_index"`
	} `json:"key_frames"`
}

type uploadJSON struct {
	FrameIndex int       `json:"frame_index"`
	Phase      string    `json:"phase,omitempty"`
	UploadURL  string    `json:"upload_url"`
	ExpiresAt  time.Time `json:"expires_at"`
}

// Create serves POST /api/analyses. Guard it with Roles(athlete).
func (s *Service) Create(w http.ResponseWriter, r *http.Request) {
	if s.db == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "")
		return
	}
	sess, _ := auth.SessionFrom(r.Context())
	uid, ok := parseUUID(sess.User.ID)
	if !ok {
		writeError(w, http.StatusInternalServerError, "internal", "")
		return
	}

	var req createRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", fmt.Sprintf("The request is larger than %d MB.", MaxBodyBytes>>20))
			return
		}
		writeError(w, http.StatusBadRequest, "bad_json", "The request is not valid JSON for this endpoint.")
		return
	}
	if err := pose.Validate(req.PoseSequence); err != nil {
		var pe *pose.Error
		if errors.As(err, &pe) {
			writeError(w, http.StatusUnprocessableEntity, pe.Reason, pe.Message)
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "")
		return
	}

	if req.Handedness != string(store.HandednessRight) && req.Handedness != string(store.HandednessLeft) {
		writeError(w, http.StatusUnprocessableEntity, "bad_handedness", "Say which arm bowls (or which way you bat): right or left.")
		return
	}
	shot, err := s.db.Queries.GetShotByCode(r.Context(), req.Shot)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusUnprocessableEntity, "unknown_shot", "Choose a shot from the list.")
		return
	}
	if err != nil {
		s.internal(w, r, "get shot", err)
		return
	}
	hand := scoring.Handedness(req.Handedness)
	clip, err := scoring.Prepare(req.PoseSequence, hand)
	if s.refuse(w, r, err) {
		return
	}
	res, scored, err := s.score(r.Context(), req, clip.View, hand)
	if s.refuse(w, r, err) {
		return
	}

	var indexes []int
	var phases []string
	switch {
	case s.blobs == nil: // with no storage the key frames are ignored, not refused
	case scored:
		// The key frames are the phases: the browser cuts these frames.
		for _, ph := range scoring.PhaseNames {
			if f := res.Phases.Frame(ph); !slices.Contains(indexes, f) {
				indexes, phases = append(indexes, f), append(phases, ph)
			}
		}
	default:
		n := len(req.PoseSequence.Frames)
		if k := len(req.KeyFrames); k < MinKeyFrames || k > MaxKeyFrames {
			writeError(w, http.StatusUnprocessableEntity, "key_frame_count", fmt.Sprintf("Send %d to %d key frames, not %d.", MinKeyFrames, MaxKeyFrames, k))
			return
		}
		for _, k := range req.KeyFrames {
			if k.FrameIndex < 0 || k.FrameIndex >= n || slices.Contains(indexes, k.FrameIndex) {
				writeError(w, http.StatusUnprocessableEntity, "key_frame_index", fmt.Sprintf("Key frame %d is not a new frame of this clip (0 to %d).", k.FrameIndex, n-1))
				return
			}
			indexes = append(indexes, k.FrameIndex)
		}
		slices.Sort(indexes)
		phases = make([]string, len(indexes))
	}

	since := pgtype.Timestamptz{Time: time.Now().Add(-24 * time.Hour), Valid: true}
	count, err := s.db.Queries.CountAnalysesSince(r.Context(), store.CountAnalysesSinceParams{UserID: uid, CreatedAt: since})
	if err != nil {
		s.internal(w, r, "count analyses", err)
		return
	}
	if count >= int64(s.DailyLimit) {
		writeError(w, http.StatusTooManyRequests, "daily_limit", fmt.Sprintf("You can save %d analyses per day. Try again tomorrow.", s.DailyLimit))
		return
	}

	encoded, err := pose.Encode(req.PoseSequence)
	if err != nil {
		s.internal(w, r, "encode pose sequence", err)
		return
	}
	params := store.CreateAnalysisParams{
		UserID:       uid,
		Fps:          float32(req.PoseSequence.FPS),
		FrameCount:   int32(len(req.PoseSequence.Frames)),
		PoseSequence: encoded,
		ShotID:       pgtype.Int2{Int16: shot.ID, Valid: true},
		Handedness:   store.NullHandedness{Handedness: store.Handedness(req.Handedness), Valid: true},
		View:         store.NullClipView{ClipView: store.ClipView(clip.View), Valid: true},
	}
	if scored {
		if err := fillScore(&params, res); err != nil {
			s.internal(w, r, "encode score", err)
			return
		}
	}
	var id pgtype.UUID
	var paths []string
	err = s.db.Tx(r.Context(), func(q *store.Queries) error {
		row, err := q.CreateAnalysis(r.Context(), params)
		if err != nil {
			return err
		}
		id = row.ID
		for k, i := range indexes {
			// The path holds only random ids: no user id, no name.
			p := fmt.Sprintf("analyses/%s/%d.jpg", id.String(), i)
			ph := pgtype.Text{String: phases[k], Valid: phases[k] != ""}
			if _, err := q.CreateKeyFrame(r.Context(), store.CreateKeyFrameParams{AnalysisID: id, FrameIndex: int32(i), ObjectPath: p, Phase: ph}); err != nil {
				return err
			}
			paths = append(paths, p)
		}
		return nil
	})
	if err != nil {
		s.internal(w, r, "create analysis", err)
		return
	}

	uploads := make([]uploadJSON, 0, len(paths))
	for i, p := range paths {
		u, expires, err := s.blobs.UploadURL(r.Context(), p)
		if err != nil {
			s.internal(w, r, "sign upload URL", err)
			return
		}
		uploads = append(uploads, uploadJSON{FrameIndex: indexes[i], Phase: phases[i], UploadURL: u, ExpiresAt: expires.UTC()})
	}
	slog.InfoContext(r.Context(), "analysis: created", "user", sess.User.ID, "analysis", id.String(),
		"frames", len(req.PoseSequence.Frames), "stored_bytes", len(encoded), "key_frames", len(uploads),
		"shot", req.Shot, "view", clip.View, "scored", scored, "score", res.Score)
	writeJSON(w, http.StatusCreated, map[string]any{"id": id.String(), "key_frames": uploads})
}

// score scores the clip when its shot + view gate is on and has a scorer.
// scored is false for every other shot + view: the analysis is saved
// without a score ("not enough pro references yet").
func (s *Service) score(ctx context.Context, req createRequest, view scoring.View, hand scoring.Handedness) (scoring.Result, bool, error) {
	if s.refs == nil || !reference.IsScored(req.Shot, string(view)) {
		return scoring.Result{}, false, nil
	}
	gate, err := s.db.Queries.GetShotGate(ctx, store.GetShotGateParams{Code: req.Shot, View: store.ClipView(view)})
	if err != nil || !gate.Enabled {
		return scoring.Result{}, false, err
	}
	set, err := s.refs.Set(ctx, req.Shot, string(view))
	if err != nil {
		return scoring.Result{}, false, err
	}
	res, err := scoring.FastBowling(req.PoseSequence, hand, set)
	return res, err == nil, err
}

// refuse answers a scoring rejection with 422 and its plain message, any
// other error with 500. It reports whether it answered.
func (s *Service) refuse(w http.ResponseWriter, r *http.Request, err error) bool {
	if err == nil {
		return false
	}
	var rj *scoring.Rejection
	if errors.As(err, &rj) {
		writeError(w, http.StatusUnprocessableEntity, rj.Reason, rj.Message)
		return true
	}
	s.internal(w, r, "score", err)
	return true
}

// sheetJSON is what the metrics column holds: the sheet, every reference's
// distance and the skeleton plate.
type sheetJSON struct {
	Sheet   []scoring.Mark  `json:"sheet"`
	Matches []scoring.Match `json:"matches"`
	Plate   []scoring.Plate `json:"plate"`
}

func fillScore(p *store.CreateAnalysisParams, res scoring.Result) error {
	var err error
	if p.Metrics, err = json.Marshal(sheetJSON{Sheet: res.Sheet, Matches: res.Matches, Plate: res.Plate}); err != nil {
		return err
	}
	faults := res.Faults
	if faults == nil {
		faults = []scoring.Fault{}
	}
	if p.Faults, err = json.Marshal(faults); err != nil {
		return err
	}
	if p.Phases, err = json.Marshal(res.Phases); err != nil {
		return err
	}
	if err := p.ClosestReferenceID.Scan(res.Closest.ID); err != nil {
		return err
	}
	p.Score = pgtype.Int2{Int16: int16(res.Score), Valid: true}
	p.DtwDistance = pgtype.Float4{Float32: float32(res.Closest.Cost), Valid: true}
	return nil
}

// CheckKeyFrames serves POST /api/analyses/{id}/key-frames/check. The
// browser calls it after its uploads. Each pending key frame is checked in
// Blob Storage: a JPEG of a sane size becomes uploaded; anything else is
// deleted and marked rejected; a missing one stays pending. The upload URL
// may only create, so a checked blob cannot be replaced afterwards. The
// sweep (Sweep) settles whatever is left once the upload URLs expire.
func (s *Service) CheckKeyFrames(w http.ResponseWriter, r *http.Request) {
	a, ok := s.ownAnalysis(w, r)
	if !ok {
		return
	}
	frames, err := s.db.Queries.ListKeyFrames(r.Context(), a.ID)
	if err != nil {
		s.internal(w, r, "list key frames", err)
		return
	}
	for _, k := range frames {
		if k.State != store.KeyFrameStatePending || s.blobs == nil {
			continue
		}
		state, size, err := s.judge(r.Context(), k)
		if errors.Is(err, blob.ErrNotFound) {
			continue // not uploaded (yet)
		}
		if err != nil {
			s.internal(w, r, "check key frame", err)
			return
		}
		if err := s.db.Queries.SetKeyFrameState(r.Context(), store.SetKeyFrameStateParams{ID: k.ID, State: state, ByteSize: size}); err != nil {
			s.internal(w, r, "set key frame state", err)
			return
		}
	}
	s.writeAnalysis(w, r, a)
}

// judge looks at a key frame's blob: a JPEG of a sane size is uploaded;
// anything else is deleted and rejected. A missing blob is ErrNotFound.
func (s *Service) judge(ctx context.Context, k store.KeyFrame) (store.KeyFrameState, pgtype.Int4, error) {
	info, err := s.blobs.Inspect(ctx, k.ObjectPath)
	if err != nil {
		return "", pgtype.Int4{}, err
	}
	size := pgtype.Int4{Int32: int32(min(info.Size, math.MaxInt32)), Valid: true}
	if info.Size >= MinKeyFrameBytes && info.Size <= MaxKeyFrameBytes && bytes.HasPrefix(info.Head, []byte{0xFF, 0xD8, 0xFF}) {
		return store.KeyFrameStateUploaded, size, nil
	}
	slog.WarnContext(ctx, "analysis: key frame rejected", "analysis", k.AnalysisID.String(), "frame", k.FrameIndex, "bytes", info.Size)
	return store.KeyFrameStateRejected, size, s.blobs.Delete(ctx, k.ObjectPath)
}

// Sweep settles, once, every key frame that is not uploaded and whose upload
// window closed before `now`: no upload URL for it works any more, so its
// state is final. A good JPEG nobody checked becomes uploaded; anything else
// (missing, junk, or junk uploaded again after a rejection) is deleted and
// rejected. It returns how many key frames it settled.
func (s *Service) Sweep(ctx context.Context, now time.Time) (int, error) {
	if s.db == nil || s.blobs == nil {
		return 0, nil
	}
	closed := pgtype.Timestamptz{Time: now.Add(-blob.UploadTTL - time.Minute), Valid: true} // a minute for clock skew
	frames, err := s.db.Queries.ListUnsettledKeyFrames(ctx, closed)
	if err != nil {
		return 0, err
	}
	for _, k := range frames {
		state, size, err := store.KeyFrameStateRejected, pgtype.Int4{}, error(nil)
		if k.State == store.KeyFrameStatePending {
			state, size, err = s.judge(ctx, k)
		} else {
			err = s.blobs.Delete(ctx, k.ObjectPath) // rejected earlier: remove anything uploaded since
		}
		if errors.Is(err, blob.ErrNotFound) {
			state, err = store.KeyFrameStateRejected, nil
		}
		if err != nil {
			return 0, err
		}
		if err := s.db.Queries.SettleKeyFrame(ctx, store.SettleKeyFrameParams{ID: k.ID, State: state, ByteSize: size}); err != nil {
			return 0, err
		}
	}
	return len(frames), nil
}

// RunSweeper calls Sweep every `every` until ctx ends. Each replica runs
// one; two sweeps of the same key frame are harmless (the update is
// conditional and a delete of a missing blob is not an error).
func (s *Service) RunSweeper(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if n, err := s.Sweep(ctx, time.Now()); err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "analysis: key frame sweep", "err", err)
		} else if n > 0 {
			slog.InfoContext(ctx, "analysis: key frames settled", "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Get serves GET /api/analyses/{id}. Guard it with Roles(athlete); only the
// owner finds the analysis, everyone else gets 404.
func (s *Service) Get(w http.ResponseWriter, r *http.Request) {
	if a, ok := s.ownAnalysis(w, r); ok {
		s.writeAnalysis(w, r, a)
	}
}

// Delete serves DELETE /api/analyses/{id}. Guard it with Roles(athlete);
// only the owner finds the analysis, everyone else gets 404.
//
// The key frame pictures are deleted from Blob Storage first, then the rows
// (key frames and profile picks go by ON DELETE CASCADE). If a picture
// delete fails, the rows stay and the athlete can try again, so no picture
// is ever left without the row that points to it. While an upload URL of
// the analysis still works, the delete waits (409): a picture uploaded
// after the delete would have no row left for the sweep to find.
func (s *Service) Delete(w http.ResponseWriter, r *http.Request) {
	a, ok := s.ownAnalysis(w, r)
	if !ok {
		return
	}
	frames, err := s.db.Queries.ListKeyFrames(r.Context(), a.ID)
	if err != nil {
		s.internal(w, r, "list key frames", err)
		return
	}
	if s.blobs != nil {
		open := time.Now().Add(-blob.UploadTTL - time.Minute) // a minute for clock skew, as in Sweep
		for _, k := range frames {
			if k.State == store.KeyFrameStatePending && k.CreatedAt.Time.After(open) {
				writeError(w, http.StatusConflict, "uploading", "The key frames are still uploading. Try again in a few minutes.")
				return
			}
		}
		for _, k := range frames {
			if err := s.blobs.Delete(r.Context(), k.ObjectPath); err != nil { // a missing picture is not an error
				s.internal(w, r, "delete key frame", err)
				return
			}
		}
	}
	sess, _ := auth.SessionFrom(r.Context())
	uid, _ := parseUUID(sess.User.ID)
	if _, err := s.db.Queries.DeleteOwnAnalysis(r.Context(), store.DeleteOwnAnalysisParams{ID: a.ID, UserID: uid}); err != nil {
		s.internal(w, r, "delete analysis", err)
		return
	}
	slog.InfoContext(r.Context(), "analysis: deleted", "user", sess.User.ID, "analysis", a.ID.String(), "key_frames", len(frames))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// ownAnalysis loads the analysis in the path if the signed-in user owns it.
// A missing, malformed or someone else's id answers 404, so ids of other
// people's analyses cannot be probed.
func (s *Service) ownAnalysis(w http.ResponseWriter, r *http.Request) (store.GetOwnAnalysisRow, bool) {
	if s.db == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "")
		return store.GetOwnAnalysisRow{}, false
	}
	sess, _ := auth.SessionFrom(r.Context())
	id, ok1 := parseUUID(r.PathValue("id"))
	uid, ok2 := parseUUID(sess.User.ID)
	if !ok1 || !ok2 {
		writeError(w, http.StatusNotFound, "not_found", "")
		return store.GetOwnAnalysisRow{}, false
	}
	a, err := s.db.Queries.GetOwnAnalysis(r.Context(), store.GetOwnAnalysisParams{ID: id, UserID: uid})
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "")
		return a, false
	}
	if err != nil {
		s.internal(w, r, "get analysis", err)
		return a, false
	}
	return a, true
}

type keyFrameJSON struct {
	FrameIndex int    `json:"frame_index"`
	Phase      string `json:"phase,omitempty"` // the phase it shows, when scored
	State      string `json:"state"`           // pending | uploaded | rejected
	URL        string `json:"url,omitempty"`   // read URL, only when uploaded
}

type shotJSON struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

type closestJSON struct {
	ID     string  `json:"id"`
	Player string  `json:"player"`
	Cost   float64 `json:"cost"` // DTW distance, degrees per aligned frame
}

type analysisJSON struct {
	ID           string         `json:"id"`
	CreatedAt    time.Time      `json:"created_at"`
	FPS          float64        `json:"fps"`
	FrameCount   int            `json:"frame_count"`
	Duration     float64        `json:"duration_s"`
	PoseSequence pose.Sequence  `json:"pose_sequence"`
	KeyFramesOn  bool           `json:"key_frames_on"`
	KeyFrames    []keyFrameJSON `json:"key_frames"`

	// Status is "scored", or "not_scored" when the shot + view has no open
	// gate (not enough pro references yet). Saved before slice 5: no shot.
	Status     string          `json:"status"`
	Shot       *shotJSON       `json:"shot"`
	View       *string         `json:"view"`
	Handedness *string         `json:"handedness"`
	Score      *int            `json:"score"`
	Phases     *scoring.Phases `json:"phases"`
	Closest    *closestJSON    `json:"closest"`
	Sheet      []scoring.Mark  `json:"sheet"`
	Faults     []scoring.Fault `json:"faults"`
	Plate      []scoring.Plate `json:"plate"`
	// Coaching is the coach agent's note and drill plan, once it ran
	// (POST /api/analyses/{id}/coach); null before.
	Coaching *coach.View `json:"coaching"`
}

func (s *Service) writeAnalysis(w http.ResponseWriter, r *http.Request, a store.GetOwnAnalysisRow) {
	seq, err := pose.Decode(a.PoseSequence)
	if err != nil {
		s.internal(w, r, "decode pose sequence", err)
		return
	}
	frames, err := s.db.Queries.ListKeyFrames(r.Context(), a.ID)
	if err != nil {
		s.internal(w, r, "list key frames", err)
		return
	}
	out := analysisJSON{
		ID:           a.ID.String(),
		CreatedAt:    a.CreatedAt.Time.UTC(),
		FPS:          seq.FPS,
		FrameCount:   int(a.FrameCount),
		Duration:     math.Round(seq.Duration()*100) / 100,
		PoseSequence: seq,
		KeyFramesOn:  s.blobs != nil,
		KeyFrames:    []keyFrameJSON{},
		Status:       "not_scored",
	}
	if err := scoreFields(&out, a); err != nil {
		s.internal(w, r, "decode score", err)
		return
	}
	if out.Coaching, err = coach.PublicView(a.Coaching); err != nil {
		s.internal(w, r, "decode coaching", err)
		return
	}
	for _, k := range frames {
		kj := keyFrameJSON{FrameIndex: int(k.FrameIndex), Phase: k.Phase.String, State: string(k.State)}
		if k.State == store.KeyFrameStateUploaded && s.blobs != nil {
			if kj.URL, err = s.blobs.ReadURL(r.Context(), k.ObjectPath); err != nil {
				s.internal(w, r, "sign read URL", err)
				return
			}
		}
		out.KeyFrames = append(out.KeyFrames, kj)
	}
	writeJSON(w, http.StatusOK, out)
}

// scoreFields copies the stored shot and score into the answer.
func scoreFields(out *analysisJSON, a store.GetOwnAnalysisRow) error {
	if a.ShotCode.Valid {
		out.Shot = &shotJSON{Code: a.ShotCode.String, Name: a.ShotName.String}
	}
	if a.View.Valid {
		v := string(a.View.ClipView)
		out.View = &v
	}
	if a.Handedness.Valid {
		h := string(a.Handedness.Handedness)
		out.Handedness = &h
	}
	if !a.Score.Valid {
		return nil
	}
	score := int(a.Score.Int16)
	out.Status, out.Score = "scored", &score
	var sheet sheetJSON
	if err := json.Unmarshal(a.Metrics, &sheet); err != nil {
		return err
	}
	out.Sheet, out.Plate = sheet.Sheet, sheet.Plate
	if err := json.Unmarshal(a.Faults, &out.Faults); err != nil {
		return err
	}
	out.Phases = new(scoring.Phases)
	if err := json.Unmarshal(a.Phases, out.Phases); err != nil {
		return err
	}
	out.Closest = &closestJSON{Player: a.ClosestPlayer.String, Cost: math.Round(float64(a.DtwDistance.Float32)*10) / 10}
	if a.ClosestReferenceID.Valid {
		out.Closest.ID = a.ClosestReferenceID.String()
	} else if out.Closest.Player == "" {
		out.Closest.Player = "a removed reference"
	}
	return nil
}

func (s *Service) internal(w http.ResponseWriter, r *http.Request, what string, err error) {
	if errors.Is(err, context.Canceled) {
		return // the browser went away
	}
	slog.ErrorContext(r.Context(), "analysis: "+what, "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "")
}

func parseUUID(s string) (pgtype.UUID, bool) {
	var u pgtype.UUID
	if len(s) != 36 || u.Scan(s) != nil {
		return u, false
	}
	return u, true
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, reason, message string) {
	body := map[string]string{"error": reason}
	if message != "" {
		body["message"] = message
	}
	writeJSON(w, code, body)
}
