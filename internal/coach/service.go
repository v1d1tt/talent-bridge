package coach

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/v1d1tt/talent-bridge/internal/auth"
	"github.com/v1d1tt/talent-bridge/internal/database"
	"github.com/v1d1tt/talent-bridge/internal/httpjson"
	"github.com/v1d1tt/talent-bridge/internal/scoring"
	"github.com/v1d1tt/talent-bridge/internal/store"
)

// MaxRuns is how many model runs one analysis may use: the first, plus
// retries after a model error or a timeout. Each run costs money, and a
// fallback is a fine answer, so the cap is small.
const MaxRuns = 3

// DefaultDailyRunCap is how many model runs the coach may start in one UTC
// day, over all athletes. One run costs a fraction of a cent, and one athlete
// can start at most 30 x 3 a day; the cap bounds the bill when many accounts
// ask at once. COACH_MAX_RUNS_PER_DAY changes it. Past the cap every note is
// the template note (reason daily_cap) until the next UTC day.
const DefaultDailyRunCap = 300

// A request that finds another request's run going waits for its note,
// checking every pollEvery, for up to waitForRun: the coach's own time
// limit, so the wait ends inside the server's 30 s write timeout.
const (
	waitForRun = DefaultTimeout
	pollEvery  = 250 * time.Millisecond
)

// Service serves POST /api/analyses/{id}/coach.
type Service struct {
	db    *database.DB
	coach *Coach

	// DailyRunCap is the most model runs started per UTC day, over all
	// athletes and server instances (counted in coach_day_runs).
	DailyRunCap int
}

// NewService returns the service. A nil model means the coach agent is off
// (no API key): every analysis gets the template fallback.
func NewService(db *database.DB, coach *Coach) *Service {
	return &Service{db: db, coach: coach, DailyRunCap: DefaultDailyRunCap}
}

// DisabledService answers 503: the server has no database.
func DisabledService() *Service { return &Service{} }

// View is the coaching as the result page shows it: no tool trace, no
// token counts, no grounding problems (those stay in the database and the
// log).
type View struct {
	Source    string        `json:"source"`
	Reason    string        `json:"reason,omitempty"`
	Model     string        `json:"model,omitempty"`
	Reply     Reply         `json:"reply"`
	Drills    []FaultDrills `json:"drills"` // the server's drills under each fault
	CreatedAt time.Time     `json:"created_at"`
}

// PublicView turns stored coaching into its View; nil when there is none.
func PublicView(stored []byte) (*View, error) {
	if len(stored) == 0 {
		return nil, nil
	}
	var c struct {
		Coaching
		// Plan is the 4-week plan coaching stored before drills moved under
		// each fault (2026-11-30); its drills are regrouped by fault.
		Plan *struct {
			Focus []string `json:"focus"`
			Weeks []struct {
				Drills []struct {
					DrillView
					For string `json:"for"`
				} `json:"drills"`
			} `json:"weeks"`
		} `json:"plan"`
	}
	if err := json.Unmarshal(stored, &c); err != nil {
		return nil, err
	}
	if c.Drills == nil && c.Plan != nil {
		c.Drills = []FaultDrills{}
		for _, code := range c.Plan.Focus {
			fd := FaultDrills{Fault: code, Drills: []DrillView{}}
			for _, w := range c.Plan.Weeks {
				for _, d := range w.Drills {
					if d.For == code && len(fd.Drills) < MaxDrills && !slices.ContainsFunc(fd.Drills, func(x DrillView) bool { return x.Code == d.Code }) {
						fd.Drills = append(fd.Drills, d.DrillView)
					}
				}
			}
			c.Drills = append(c.Drills, fd)
		}
	}
	if c.Drills == nil {
		c.Drills = []FaultDrills{}
	}
	return &View{Source: c.Source, Reason: c.Reason, Model: c.Model, Reply: c.Reply, Drills: c.Drills, CreatedAt: c.CreatedAt}, nil
}

// retryReasons are the fallback reasons a new request may run the model
// again for. A not-grounded fallback is final: the model had its tries.
func (s *Service) retryReasons() []string {
	if s.coach.Model == nil {
		return []string{}
	}
	return []string{ReasonModelError, ReasonTimeout, ReasonModelOff, ReasonDailyCap}
}

// Coach serves POST /api/analyses/{id}/coach. Guard it with
// Roles(athlete); only the owner finds the analysis (others get 404), and
// the guard checks the CSRF token. It returns the stored coaching when
// there is one; otherwise it runs the agent (or the template fallback),
// stores the result and returns it.
func (s *Service) Coach(w http.ResponseWriter, r *http.Request) {
	if s.db == nil {
		httpjson.Error(w, http.StatusServiceUnavailable, "unavailable", "")
		return
	}
	sess, _ := auth.SessionFrom(r.Context())
	id, ok1 := httpjson.ParseUUID(r.PathValue("id"))
	uid, ok2 := httpjson.ParseUUID(sess.User.ID)
	if !ok1 || !ok2 {
		httpjson.Error(w, http.StatusNotFound, "not_found", "")
		return
	}
	q := s.db.Queries
	row, err := q.GetCoachSession(r.Context(), store.GetCoachSessionParams{ID: id, UserID: uid})
	if errors.Is(err, pgx.ErrNoRows) {
		httpjson.Error(w, http.StatusNotFound, "not_found", "")
		return
	}
	if err != nil {
		s.internal(w, r, "get analysis", err)
		return
	}
	if !row.Score.Valid {
		httpjson.Error(w, http.StatusConflict, "not_scored", "This session has no score yet, so there is nothing to coach.")
		return
	}

	// The note's state machine (run.go): run the model, wait for another
	// request's run, or serve what is stored.
	ctx := r.Context()
	waitUntil := time.Now().Add(waitForRun)
	for races := 0; ; {
		_, err = q.ClaimCoachRun(ctx, store.ClaimCoachRunParams{ID: id, UserID: uid, MaxAttempts: MaxRuns, RetryReasons: s.retryReasons(), LeaseSeconds: RunLease.Seconds()})
		if err == nil {
			break // claimed: this request runs the model
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			s.internal(w, r, "claim coach run", err)
			return
		}
		run, err := q.GetCoachRun(ctx, store.GetCoachRunParams{ID: id, UserID: uid, LeaseSeconds: RunLease.Seconds()})
		if err != nil {
			s.internal(w, r, "read coach run", err)
			return
		}
		facts := RunFacts{Source: run.Source, Reason: run.Reason, Attempts: int(run.CoachAttempts), Running: run.Running}
		switch Decide(RunStateOf(facts, s.retryReasons()), facts.Attempts, MaxRuns) {
		case StepServe:
			s.writeStored(w, r, id, uid) // the note is final, or the runs are used up
			return
		case StepRun:
			// The lease ended or the note changed between the two reads:
			// claim again. The claim and Decide agree, so this repeats only
			// on such a race.
			if races++; races > 3 {
				s.writeStored(w, r, id, uid)
				return
			}
		case StepWait:
			if time.Now().After(waitUntil) {
				httpjson.Error(w, http.StatusConflict, "coach_writing", "The coach is still writing this note. Try again in a moment.")
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(pollEvery):
			}
		}
	}
	stored := false
	defer func() {
		if !stored { // an error before the save: free the lease for the next request
			_ = q.ReleaseCoachRun(context.WithoutCancel(ctx), store.ReleaseCoachRunParams{ID: id, UserID: uid})
		}
	}()

	session, err := s.session(r.Context(), row)
	if err != nil {
		s.internal(w, r, "build session", err)
		return
	}
	drills, err := q.ListDrills(r.Context())
	if err != nil {
		s.internal(w, r, "list drills", err)
		return
	}
	cat, err := catalogueFrom(drills)
	if err != nil {
		s.internal(w, r, "drill catalogue", err)
		return
	}
	c := *s.coach
	c.Catalogue = cat
	// The run goes on if the browser leaves: the result is stored for the
	// next visit. The coach has its own time limit.
	// A paid run takes one of the day's runs. With none left, the note is
	// the template note, stored as a retryable fallback: a later request
	// replaces it with the agent's note once a run is free.
	var out Coaching
	capped := false
	if c.Model != nil {
		if capped, err = s.dayCapUsed(ctx); err != nil {
			s.internal(w, r, "take coach run", err)
			return
		}
	}
	if capped {
		slog.WarnContext(ctx, "coach: the daily cap of model runs is used up", "cap", s.DailyRunCap, "analysis", id.String())
		out, err = c.fallback(session, ReasonDailyCap, time.Now(), nil)
	} else {
		out, err = c.Run(context.WithoutCancel(r.Context()), session)
	}
	if err != nil {
		s.internal(w, r, "run coach", err)
		return
	}
	b, err := json.Marshal(out)
	if err != nil {
		s.internal(w, r, "encode coaching", err)
		return
	}
	if _, err := q.SaveCoaching(context.WithoutCancel(r.Context()), store.SaveCoachingParams{ID: id, UserID: uid, Coaching: b}); err != nil {
		s.internal(w, r, "save coaching", err)
		return
	}
	stored = true
	slog.InfoContext(r.Context(), "coach: ran", "analysis", id.String(), "source", out.Source, "reason", out.Reason,
		"model", out.Model, "submits", out.Submits, "tools", out.ToolCalls, "problems", len(out.Problems),
		"latency_ms", out.LatencyMS, "tokens_in", out.Usage.Input, "tokens_out", out.Usage.Output+out.Usage.Thoughts)
	// Read back: a parallel request may have stored the agent's coaching first.
	s.writeStored(w, r, id, uid)
}

// dayCapUsed takes one of the day's model runs. It reports true when none is
// left (coach_day_runs, over all athletes and instances).
func (s *Service) dayCapUsed(ctx context.Context) (bool, error) {
	_, err := s.db.Queries.TakeCoachDayRun(ctx, int32(s.DailyRunCap))
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil
	}
	return false, err
}

func (s *Service) writeStored(w http.ResponseWriter, r *http.Request, id, uid pgtype.UUID) {
	row, err := s.db.Queries.GetCoachSession(r.Context(), store.GetCoachSessionParams{ID: id, UserID: uid})
	if err != nil {
		s.internal(w, r, "reload analysis", err)
		return
	}
	v, err := PublicView(row.Coaching)
	if err != nil {
		s.internal(w, r, "decode coaching", err)
		return
	}
	if v == nil {
		httpjson.Error(w, http.StatusTooManyRequests, "coach_limit", "The coach could not write a note for this session. Try again later.")
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]any{"coaching": v})
}

// session builds what the tools may see: this analysis, and the athlete's
// own earlier sessions of the same shot.
func (s *Service) session(ctx context.Context, row store.GetCoachSessionRow) (Session, error) {
	out := Session{Shot: row.ShotName.String, ShotCode: row.ShotCode.String, Score: int(row.Score.Int16), FirstName: row.DisplayName, History: []Past{}}
	if err := json.Unmarshal(row.Faults, &out.Faults); err != nil {
		return out, err
	}
	var sheet struct {
		Sheet   []scoring.Mark  `json:"sheet"`
		Matches []scoring.Match `json:"matches"`
	}
	if err := json.Unmarshal(row.Metrics, &sheet); err != nil {
		return out, err
	}
	out.Sheet = sheet.Sheet
	for _, m := range sheet.Matches {
		out.Matches = append(out.Matches, Match{Player: m.Player, Cost: m.Cost})
	}
	past, err := s.db.Queries.RecentScoredSessions(ctx, store.RecentScoredSessionsParams{UserID: row.UserID, ShotID: row.ShotID, CreatedAt: row.CreatedAt})
	if err != nil {
		return out, err
	}
	for _, p := range past {
		var faults []scoring.Fault
		if err := json.Unmarshal(p.Faults, &faults); err != nil {
			return out, err
		}
		item := Past{DaysAgo: int(row.CreatedAt.Time.Sub(p.CreatedAt.Time).Hours() / 24), Score: int(p.Score.Int16)}
		if len(faults) > 0 {
			item.TopFault = FaultCode(faults[0])
		}
		out.History = append(out.History, item)
	}
	return out, nil
}

func catalogueFrom(rows []store.ListDrillsRow) (*Catalogue, error) {
	drills := make([]Drill, len(rows))
	for i, d := range rows {
		drills[i] = Drill{Code: d.Code, Name: d.Name, Description: d.Description, Dose: d.Dose, Group: d.DrillGroup, Fixes: d.Fixes}
	}
	return NewCatalogue(drills)
}

// LoadCatalogue reads the drill catalogue from the database.
func LoadCatalogue(ctx context.Context, db *database.DB) (*Catalogue, error) {
	rows, err := db.Queries.ListDrills(ctx)
	if err != nil {
		return nil, err
	}
	return catalogueFrom(rows)
}

func (s *Service) internal(w http.ResponseWriter, r *http.Request, what string, err error) {
	slog.ErrorContext(r.Context(), "coach: "+what, "err", err)
	httpjson.Error(w, http.StatusInternalServerError, "internal", "")
}
