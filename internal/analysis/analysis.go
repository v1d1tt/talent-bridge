// Package analysis detects, saves and serves analyses (sessions): the pose
// sequence the browser made from a clip, its score, and its 2-3 key frames
// in Blob Storage.
//
// Only a shot + view whose shot gate is on is offered: detection chooses
// among those sets, and a save of any other shot + view is refused (ADR
// 0010). Scoring happens on save, on the server, and only there (ADR 0002):
// the request carries the pose sequence, the shot the athlete confirmed and
// the handedness, and any other field (a score, faults) is refused. Saving
// and scoring are one step because the phases pick the key frames, and the
// browser holds the video only while it saves (docs/learning/05.md).
//
//	POST /api/analyses/detect                  athlete: guess the shot of a pose sequence (nothing is stored)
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
	"io"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/v1d1tt/talent-bridge/internal/auth"
	"github.com/v1d1tt/talent-bridge/internal/blob"
	"github.com/v1d1tt/talent-bridge/internal/coach"
	"github.com/v1d1tt/talent-bridge/internal/database"
	"github.com/v1d1tt/talent-bridge/internal/httpjson"
	"github.com/v1d1tt/talent-bridge/internal/pose"
	"github.com/v1d1tt/talent-bridge/internal/reference"
	"github.com/v1d1tt/talent-bridge/internal/scoring"
	"github.com/v1d1tt/talent-bridge/internal/store"
)

// Limits on what one request and one athlete may do.
const (
	MaxBodyBytes      = 4 << 20   // 600 frames x 33 x 6 numbers is about 1.5 MB as JSON
	MaxKeyFrameBytes  = 512 << 10 // a 640 px JPEG is about 30-80 KB
	MinKeyFrameBytes  = 100       // a smaller "JPEG" is not a picture
	DefaultDailyLimit = 30        // analyses per athlete per 24 hours (Neon has 1 GB)
	// DefaultDetectPerMinute: detections per athlete per minute. Each one
	// runs DTW against every offered reference; reading a clip on the
	// device takes longer than 6 seconds, so a person never needs more.
	DefaultDetectPerMinute = 10
	// DefaultCreatePerMinute: saves per athlete per minute. A save scores
	// the clip (DTW against every reference of the shot), so a script must
	// not spend that work on clips the daily limit will refuse. A person
	// films, reads and confirms a clip in more than 10 seconds.
	DefaultCreatePerMinute = 6
)

// Service holds the database and the key frame store. A nil store means
// key frames are off; analyses are still saved.
type Service struct {
	db    *database.DB
	blobs *blob.Store
	refs  *reference.Service

	// DailyLimit is how many analyses one athlete may save per 24 hours.
	DailyLimit int
	// DetectPerMinute is how many detections one athlete may ask for per
	// minute (per server instance; at most 2 run).
	DetectPerMinute int
	// CreatePerMinute is how many saves one athlete may ask for per minute
	// (per server instance; at most 2 run).
	CreatePerMinute int

	mu      sync.Mutex
	detects map[string]*minute // user id -> this minute's count
	creates map[string]*minute // user id -> this minute's count
}

type minute struct {
	start time.Time
	n     int
}

// allowDetect counts one detection for a user in a fixed one-minute window.
func (s *Service) allowDetect(user string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return countMinute(&s.detects, user, now) <= s.DetectPerMinute
}

// allowCreate counts one save request for a user in a fixed one-minute
// window. Refused requests count too, so a script that keeps asking stays
// refused.
func (s *Service) allowCreate(user string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return countMinute(&s.creates, user, now) <= s.CreatePerMinute
}

// countMinute adds one to the user's count in the current one-minute
// window and returns the new count. The caller holds s.mu.
func countMinute(counts *map[string]*minute, user string, now time.Time) int {
	if *counts == nil || len(*counts) > 10_000 { // a crude cap on memory
		*counts = map[string]*minute{}
	}
	m := (*counts)[user]
	if m == nil || now.Sub(m.start) >= time.Minute {
		m = &minute{start: now}
		(*counts)[user] = m
	}
	m.n++
	return m.n
}

// New returns the service. blobs may be nil (no Blob Storage configured).
// refs gives the reference sets for scoring.
func New(db *database.DB, blobs *blob.Store, refs *reference.Service) *Service {
	return &Service{db: db, blobs: blobs, refs: refs, DailyLimit: DefaultDailyLimit, DetectPerMinute: DefaultDetectPerMinute, CreatePerMinute: DefaultCreatePerMinute}
}

// Disabled answers 503 on every route: the server has no database.
func Disabled() *Service { return &Service{} }

// KeyFramesOn reports whether Blob Storage is configured.
func (s *Service) KeyFramesOn() bool { return s.blobs != nil }

// createRequest is the body of POST /api/analyses. Unknown fields are
// refused, so nothing else (a video, an image, a score) can ride along.
type createRequest struct {
	Shot         string        `json:"shot"`       // the confirmed shot code, for example "fast_bowling"
	Handedness   string        `json:"handedness"` // right | left (the bowling arm, or the batting side)
	PoseSequence pose.Sequence `json:"pose_sequence"`
}

// detectRequest is the body of POST /api/analyses/detect.
type detectRequest struct {
	Handedness string `json:"handedness"`
	// Group is what the athlete films: batting, pace or spin. Detection
	// picks the shot only among the offered shots of that group.
	Group        string        `json:"group"`
	PoseSequence pose.Sequence `json:"pose_sequence"`
}

type uploadJSON struct {
	FrameIndex int       `json:"frame_index"`
	Phase      string    `json:"phase,omitempty"`
	UploadURL  string    `json:"upload_url"`
	ExpiresAt  time.Time `json:"expires_at"`
}

// readPose decodes a request body into v, then checks the pose sequence
// and the handedness it holds (read after decoding, through seq and hand).
// It reports whether it answered (with an error).
func (s *Service) readPose(w http.ResponseWriter, r *http.Request, v any, seq func() pose.Sequence, hand func() string) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			httpjson.Error(w, http.StatusRequestEntityTooLarge, "too_large", fmt.Sprintf("The request is larger than %d MB.", MaxBodyBytes>>20))
			return true
		}
		httpjson.Error(w, http.StatusBadRequest, "bad_json", "The request is not valid JSON for this endpoint.")
		return true
	}
	if err := pose.Validate(seq()); err != nil {
		var pe *pose.Error
		if errors.As(err, &pe) {
			httpjson.Error(w, http.StatusUnprocessableEntity, pe.Reason, pe.Message)
			return true
		}
		httpjson.Error(w, http.StatusInternalServerError, "internal", "")
		return true
	}
	if h := hand(); h != string(store.HandednessRight) && h != string(store.HandednessLeft) {
		httpjson.Error(w, http.StatusUnprocessableEntity, "bad_handedness", "Say which arm bowls (or which way you bat): right or left.")
		return true
	}
	return false
}

type guessJSON struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

type candidateJSON struct {
	Shot     string   `json:"shot"`
	Name     string   `json:"name"`
	Distance *float64 `json:"distance"` // degrees per aligned frame; null when the shot's rules refuse the clip
	Reason   string   `json:"reason,omitempty"`
	Message  string   `json:"message,omitempty"`
}

// detectJSON is the answer of POST /api/analyses/detect.
type detectJSON struct {
	View       string          `json:"view"`
	Guess      *guessJSON      `json:"guess"`      // null when no offered shot matches
	Confidence *float64        `json:"confidence"` // 0..1; null when only one shot is offered in this view
	Candidates []candidateJSON `json:"candidates"` // every offered shot of the view, nearest first
}

// Detect serves POST /api/analyses/detect. Guard it with Roles(athlete).
// It stores nothing: the athlete confirms or changes the guess, then saves
// with POST /api/analyses.
func (s *Service) Detect(w http.ResponseWriter, r *http.Request) {
	if s.db == nil {
		httpjson.Error(w, http.StatusServiceUnavailable, "unavailable", "")
		return
	}
	sess, _ := auth.SessionFrom(r.Context())
	if !s.allowDetect(sess.User.ID, time.Now()) {
		httpjson.Error(w, http.StatusTooManyRequests, "detect_limit", "Too many clips in one minute. Wait a minute, then try again.")
		return
	}
	var req detectRequest
	if s.readPose(w, r, &req, func() pose.Sequence { return req.PoseSequence }, func() string { return req.Handedness }) {
		return
	}
	group := scoring.Group(req.Group)
	if group != scoring.GroupBatting && group != scoring.GroupPace && group != scoring.GroupSpin {
		httpjson.Error(w, http.StatusUnprocessableEntity, "bad_group", "Say what you film: batting, pace bowling or spin bowling.")
		return
	}
	d, err := s.detect(r.Context(), req.PoseSequence, scoring.Handedness(req.Handedness), group)
	if s.refuse(w, r, err) {
		return
	}
	names, err := s.shotNames(r.Context())
	if err != nil {
		s.internal(w, r, "list shots", err)
		return
	}
	out := detectJSON{View: string(d.View), Confidence: d.Confidence, Candidates: []candidateJSON{}}
	if d.Guess != "" {
		out.Guess = &guessJSON{Code: d.Guess, Name: names[d.Guess]}
	}
	for _, c := range d.Candidates {
		out.Candidates = append(out.Candidates, candidateJSON{Shot: c.Shot, Name: names[c.Shot], Distance: c.Distance, Reason: c.Reason, Message: c.Message})
	}
	slog.InfoContext(r.Context(), "analysis: detected", "user", sess.User.ID, "group", group, "view", d.View, "guess", d.Guess,
		"confidence", d.Confidence, "candidates", len(d.Candidates))
	httpjson.Write(w, http.StatusOK, out)
}

// detect runs shot detection among the open sets of the group.
func (s *Service) detect(ctx context.Context, seq pose.Sequence, hand scoring.Handedness, group scoring.Group) (scoring.Detection, error) {
	if s.refs == nil {
		return scoring.Detection{}, errors.New("analysis: no reference service")
	}
	sets, err := s.refs.OpenSets(ctx)
	if err != nil {
		return scoring.Detection{}, err
	}
	return scoring.Detect(scoring.InGroup(sets, group), seq, hand)
}

func (s *Service) shotNames(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.Queries.ListShots(ctx)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(rows))
	for _, x := range rows {
		names[x.Code] = x.Name
	}
	return names, nil
}

// Create serves POST /api/analyses. Guard it with Roles(athlete).
func (s *Service) Create(w http.ResponseWriter, r *http.Request) {
	if s.db == nil {
		httpjson.Error(w, http.StatusServiceUnavailable, "unavailable", "")
		return
	}
	sess, _ := auth.SessionFrom(r.Context())
	uid, ok := httpjson.ParseUUID(sess.User.ID)
	if !ok {
		httpjson.Error(w, http.StatusInternalServerError, "internal", "")
		return
	}

	// Refuse cheaply, before the body is read and the clip is scored: first
	// the per-minute limit (memory only), then a plain read of the daily
	// count. The count under the lock below stays the one that decides, so
	// saves sent at the same time cannot pass it together.
	if !s.allowCreate(sess.User.ID, time.Now()) {
		httpjson.Error(w, http.StatusTooManyRequests, "save_limit", "Too many saves in one minute. Wait a minute, then try again.")
		return
	}
	// A save sent again (the reply was lost) answers with the analysis already
	// stored: nothing is scored, and the daily limit does not refuse it.
	key, ok := httpjson.SaveKey(r)
	if !ok {
		httpjson.Error(w, http.StatusBadRequest, "bad_key", "The Idempotency-Key header is not a UUID.")
		return
	}
	if key.Valid {
		id, err := s.db.Queries.GetAnalysisBySaveKey(r.Context(), store.GetAnalysisBySaveKeyParams{UserID: uid, SaveKey: key})
		if err == nil {
			// Read the body to its end, so the connection is not cut before the answer arrives.
			_, _ = io.Copy(io.Discard, http.MaxBytesReader(w, r.Body, MaxBodyBytes))
			s.repeated(w, r, id)
			return
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			s.internal(w, r, "find saved analysis", err)
			return
		}
	}
	since := pgtype.Timestamptz{Time: time.Now().Add(-24 * time.Hour), Valid: true}
	saved, err := s.db.Queries.CountSavesSince(r.Context(), store.CountSavesSinceParams{UserID: uid, SavedAt: since})
	if err != nil {
		s.internal(w, r, "count saves", err)
		return
	}
	if saved >= int64(s.DailyLimit) {
		s.dailyLimit(w)
		return
	}

	var req createRequest
	if s.readPose(w, r, &req, func() pose.Sequence { return req.PoseSequence }, func() string { return req.Handedness }) {
		return
	}
	shot, err := s.db.Queries.GetShotByCode(r.Context(), req.Shot)
	if errors.Is(err, pgx.ErrNoRows) {
		httpjson.Error(w, http.StatusUnprocessableEntity, "unknown_shot", "Choose a shot from the list.")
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
	gate, err := s.db.Queries.GetShotGate(r.Context(), store.GetShotGateParams{Code: req.Shot, View: store.ClipView(clip.View)})
	if err != nil {
		s.internal(w, r, "get shot gate", err)
		return
	}
	if !gate.Enabled || s.refs == nil {
		httpjson.Error(w, http.StatusUnprocessableEntity, "shot_not_offered", fmt.Sprintf(
			"%s filmed %s is not offered yet: it needs %d or more pro references that pass the leave-one-pro-out test. Choose a shot that is offered.",
			shot.Name, strings.ReplaceAll(string(clip.View), "_", "-"), reference.MinReferences))
		return
	}
	set, err := s.refs.Set(r.Context(), req.Shot, string(clip.View))
	if err != nil {
		s.internal(w, r, "load reference set", err)
		return
	}
	res, err := scoring.Score(set, req.PoseSequence, hand)
	if s.refuse(w, r, err) {
		return
	}
	// The server's own guess, kept with the analysis (how often athletes
	// change it says how good detection is). A clip the detection cannot
	// read is still saved: the athlete chose the shot. The guess is made in
	// the confirmed shot's group, as the athlete's detection was.
	var guess *detectionJSON
	if d, err := s.detect(r.Context(), req.PoseSequence, hand, set.Shot.Group()); err == nil {
		guess = &detectionJSON{Shot: d.Guess, Confidence: d.Confidence}
	}

	// The key frames are the phases: the browser cuts these frames.
	var indexes []int
	var phases []string
	if s.blobs != nil {
		for _, ph := range set.Shot.PhaseNames() {
			if f := res.Phases.Frame(ph); !slices.Contains(indexes, f) {
				indexes, phases = append(indexes, f), append(phases, ph)
			}
		}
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
		SaveKey:      key,
	}
	if err := fillScore(&params, res, guess); err != nil {
		s.internal(w, r, "encode score", err)
		return
	}
	var id pgtype.UUID
	var paths []string
	errDailyLimit := errors.New("daily limit")
	errRepeated := errors.New("already saved")
	err = s.db.Tx(r.Context(), func(q *store.Queries) error {
		// The daily limit counts saves, also of analyses deleted since, under
		// a per-athlete lock, so neither delete-and-save-again nor saves sent
		// at the same time get past it.
		if err := q.LockAthleteSaves(r.Context(), uid); err != nil {
			return err
		}
		// The same save sent twice at once: the second waited for the lock.
		if key.Valid {
			found, err := q.GetAnalysisBySaveKey(r.Context(), store.GetAnalysisBySaveKeyParams{UserID: uid, SaveKey: key})
			if err == nil {
				id = found
				return errRepeated
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		since := pgtype.Timestamptz{Time: time.Now().Add(-24 * time.Hour), Valid: true}
		if err := q.DeleteOldSaves(r.Context(), store.DeleteOldSavesParams{UserID: uid, SavedAt: since}); err != nil {
			return err
		}
		count, err := q.CountSavesSince(r.Context(), store.CountSavesSinceParams{UserID: uid, SavedAt: since})
		if err != nil {
			return err
		}
		if count >= int64(s.DailyLimit) {
			return errDailyLimit
		}
		if err := q.RecordSave(r.Context(), uid); err != nil {
			return err
		}
		row, err := q.CreateAnalysis(r.Context(), params)
		if err != nil {
			return err
		}
		id = row.ID
		for k, i := range indexes {
			// The path holds only random ids: no user id, no name.
			p := fmt.Sprintf("analyses/%s/%d.jpg", id.String(), i)
			ph := pgtype.Text{String: phases[k], Valid: true}
			if _, err := q.CreateKeyFrame(r.Context(), store.CreateKeyFrameParams{AnalysisID: id, FrameIndex: int32(i), ObjectPath: p, Phase: ph}); err != nil {
				return err
			}
			paths = append(paths, p)
		}
		return nil
	})
	if errors.Is(err, errRepeated) {
		s.repeated(w, r, id)
		return
	}
	if errors.Is(err, errDailyLimit) {
		s.dailyLimit(w)
		return
	}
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
		"shot", req.Shot, "view", clip.View, "score", res.Score, "excluded", len(res.Excluded),
		"detected", guess != nil && guess.Shot == req.Shot)
	httpjson.Write(w, http.StatusCreated, map[string]any{"id": id.String(), "key_frames": uploads})
}

// repeated answers a save that was already stored: 201 as the first time,
// with new upload URLs for the key frames still waiting for their picture.
func (s *Service) repeated(w http.ResponseWriter, r *http.Request, id pgtype.UUID) {
	frames, err := s.db.Queries.ListKeyFrames(r.Context(), id)
	if err != nil {
		s.internal(w, r, "list key frames", err)
		return
	}
	uploads := []uploadJSON{}
	for _, k := range frames {
		if s.blobs == nil || k.State != store.KeyFrameStatePending || k.SettledAt.Valid {
			continue
		}
		u, expires, err := s.blobs.UploadURL(r.Context(), k.ObjectPath)
		if err != nil {
			s.internal(w, r, "sign upload URL", err)
			return
		}
		uploads = append(uploads, uploadJSON{FrameIndex: int(k.FrameIndex), Phase: k.Phase.String, UploadURL: u, ExpiresAt: expires.UTC()})
	}
	slog.InfoContext(r.Context(), "analysis: save sent again", "analysis", id.String(), "key_frames", len(uploads))
	httpjson.Write(w, http.StatusCreated, map[string]any{"id": id.String(), "key_frames": uploads})
}

// dailyLimit answers 429: the athlete has saved the most the day allows.
func (s *Service) dailyLimit(w http.ResponseWriter) {
	httpjson.Error(w, http.StatusTooManyRequests, "daily_limit", fmt.Sprintf("You can save %d analyses per day. Try again tomorrow.", s.DailyLimit))
}

// refuse answers a scoring rejection with 422 and its plain message, any
// other error with 500. It reports whether it answered.
func (s *Service) refuse(w http.ResponseWriter, r *http.Request, err error) bool {
	if err == nil {
		return false
	}
	var rj *scoring.Rejection
	if errors.As(err, &rj) {
		httpjson.Error(w, http.StatusUnprocessableEntity, rj.Reason, rj.Message)
		return true
	}
	s.internal(w, r, "score", err)
	return true
}

// detectionJSON is the server's guess at save time.
type detectionJSON struct {
	Shot       string   `json:"shot"` // empty: no offered shot matched
	Confidence *float64 `json:"confidence"`
}

// sheetJSON is what the metrics column holds: the sheet, every reference's
// distance, the references left out as near-duplicates, the skeleton plate
// and the server's own guess of the shot.
type sheetJSON struct {
	Sheet     []scoring.Mark  `json:"sheet"`
	Matches   []scoring.Match `json:"matches"`
	Excluded  []scoring.Match `json:"excluded,omitempty"`
	Plate     []scoring.Plate `json:"plate"`
	Detection *detectionJSON  `json:"detection,omitempty"`
}

func fillScore(p *store.CreateAnalysisParams, res scoring.Result, guess *detectionJSON) error {
	var err error
	if p.Metrics, err = json.Marshal(sheetJSON{Sheet: res.Sheet, Matches: res.Matches, Excluded: res.Excluded, Plate: res.Plate, Detection: guess}); err != nil {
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
				httpjson.Error(w, http.StatusConflict, "uploading", "The key frames are still uploading. Try again in a few minutes.")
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
	uid, _ := httpjson.ParseUUID(sess.User.ID)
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
		httpjson.Error(w, http.StatusServiceUnavailable, "unavailable", "")
		return store.GetOwnAnalysisRow{}, false
	}
	sess, _ := auth.SessionFrom(r.Context())
	id, ok1 := httpjson.ParseUUID(r.PathValue("id"))
	uid, ok2 := httpjson.ParseUUID(sess.User.ID)
	if !ok1 || !ok2 {
		httpjson.Error(w, http.StatusNotFound, "not_found", "")
		return store.GetOwnAnalysisRow{}, false
	}
	a, err := s.db.Queries.GetOwnAnalysis(r.Context(), store.GetOwnAnalysisParams{ID: id, UserID: uid})
	if errors.Is(err, pgx.ErrNoRows) {
		httpjson.Error(w, http.StatusNotFound, "not_found", "")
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

	// Status is "scored", or "not_scored" for an analysis saved before its
	// shot + view was offered (slices 3-5). Saved before slice 5: no shot.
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
	// PhaseNames and MetricNames are the rows and columns of the sheet,
	// from the shot's rules and the view.
	PhaseNames  []string `json:"phase_names,omitempty"`
	MetricNames []string `json:"metric_names,omitempty"`
	// Excluded are the pro references left out because the clip is one of
	// them (near-duplicates, ADR 0010).
	Excluded []closestJSON `json:"excluded,omitempty"`
	// Detected is the server's guess of the shot at save time, when there
	// was one (saved from slice 6 on).
	Detected *detectedJSON `json:"detected,omitempty"`
}

type detectedJSON struct {
	Code       string   `json:"code"`
	Confidence *float64 `json:"confidence"`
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
	httpjson.Write(w, http.StatusOK, out)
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
	for _, m := range sheet.Excluded {
		out.Excluded = append(out.Excluded, closestJSON{ID: m.ID, Player: m.Player, Cost: math.Round(m.Cost*10) / 10})
	}
	if d := sheet.Detection; d != nil && d.Shot != "" {
		out.Detected = &detectedJSON{Code: d.Shot, Confidence: d.Confidence}
	}
	if sh, ok := scoring.ShotByCode(a.ShotCode.String); ok && a.View.Valid {
		out.PhaseNames = sh.PhaseNames()
		out.MetricNames = scoring.Columns(sh.Cells(scoring.View(a.View.ClipView)))
	}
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
	httpjson.Error(w, http.StatusInternalServerError, "internal", "")
}
