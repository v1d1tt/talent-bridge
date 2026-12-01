package scouting

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/v1d1tt/talent-bridge/internal/httpjson"
	"github.com/v1d1tt/talent-bridge/internal/profile"
	"github.com/v1d1tt/talent-bridge/internal/store"
)

var (
	errNotFound = &refusal{http.StatusNotFound, "not_found", "There is no such athlete or request."}
	errAsked    = &refusal{http.StatusConflict, "already_asked", "You already have a request with this athlete."}
	errDeclined = &refusal{http.StatusConflict, "declined", "This athlete declined your request. You cannot ask again."}
)

// sendRequest is the body of POST /api/contact-requests: the message and
// the contact details the coach chooses to share once the athlete accepts.
type sendRequest struct {
	AthleteID string `json:"athlete_id"`
	Message   string `json:"message"`
	Email     string `json:"email"`
	Phone     string `json:"phone"` // optional
}

type createdJSON struct {
	ID        string    `json:"id"`
	State     string    `json:"state"`
	CreatedAt time.Time `json:"created_at"`
}

// Send serves POST /api/contact-requests. Guard it with Roles(coach).
// In one transaction, holding a per-coach lock: the athlete must be
// findable, the pair must have no live or declined request, and the coach
// must be inside the limits.
func (s *Service) Send(w http.ResponseWriter, r *http.Request) {
	coach, sess, ok := s.user(w, r)
	if !ok {
		return
	}
	var req sendRequest
	if !httpjson.Decode(w, r, &req, maxBodyBytes) {
		return
	}
	params, err := checkSend(coach, req)
	ctx := r.Context()
	var row store.CreateContactRequestRow
	if err == nil {
		err = s.db.Tx(ctx, func(q *store.Queries) error {
			if err := q.LockCoachRequests(ctx, coach); err != nil {
				return err
			}
			if _, err := q.FindableAthlete(ctx, params.AthleteID); errors.Is(err, pgx.ErrNoRows) {
				return errNotFound
			} else if err != nil {
				return err
			}
			state, err := q.PairRequestState(ctx, store.PairRequestStateParams{CoachID: coach, AthleteID: params.AthleteID})
			switch {
			case err == nil && state == store.ContactRequestStateDeclined:
				return errDeclined
			case err == nil:
				return errAsked
			case !errors.Is(err, pgx.ErrNoRows):
				return err
			}
			n, err := q.CoachRequestCounts(ctx, coach)
			if err != nil {
				return err
			}
			if s.afterCount != nil {
				s.afterCount()
			}
			if int(n.Pending) >= s.limits.MaxPending {
				return &refusal{http.StatusTooManyRequests, "too_many_pending", "You have " + strconv.Itoa(int(n.Pending)) + " requests waiting for an answer. Withdraw one, or wait for answers, before you send more."}
			}
			if int(n.LastDay) >= s.limits.PerDay {
				return &refusal{http.StatusTooManyRequests, "daily_limit", "You can send " + strconv.Itoa(s.limits.PerDay) + " requests in 24 hours. Try again later."}
			}
			row, err = q.CreateContactRequest(ctx, params)
			return err
		})
	}
	if s.failed(w, r, "send request", err) {
		return
	}
	slog.InfoContext(ctx, "scouting: request sent", "coach", sess.User.ID, "request", row.ID.String())
	httpjson.Write(w, http.StatusCreated, createdJSON{row.ID.String(), string(store.ContactRequestStatePending), row.CreatedAt.Time.UTC()})
}

func checkSend(coach pgtype.UUID, req sendRequest) (store.CreateContactRequestParams, error) {
	p := store.CreateContactRequestParams{CoachID: coach}
	if len(req.AthleteID) != 36 || p.AthleteID.Scan(req.AthleteID) != nil {
		return p, errNotFound
	}
	p.Message = trimLines(req.Message)
	if !profile.PlainText(p.Message, 1, MaxMessage, true) {
		return p, refuse("bad_message", "Write a message of 1 to %d characters, in plain text.", MaxMessage)
	}
	p.CoachEmail = strings.TrimSpace(req.Email)
	if !profile.ValidEmail(p.CoachEmail) {
		return p, refuse("bad_email", "Give an email address the athlete can reach you at.")
	}
	if ph := strings.TrimSpace(req.Phone); ph != "" {
		n, ok := profile.NormalPhone(ph)
		if !ok {
			return p, refuse("bad_phone", "Give the phone number with 8 to 15 digits, for example +91 98765 43210, or leave it empty.")
		}
		p.CoachPhone = pgtype.Text{String: n, Valid: true}
	}
	return p, nil
}

// ---------------------------------------------------------------- lists

type athleteContactJSON struct {
	Email string `json:"email"`
	Phone string `json:"phone"`
	Note  string `json:"note"`
}

type sentJSON struct {
	ID        string             `json:"id"`
	Athlete   *profile.CoachView `json:"athlete"` // null when the athlete deleted the profile
	Message   string             `json:"message"`
	State     string             `json:"state"`
	CreatedAt time.Time          `json:"created_at"`
	DecidedAt *time.Time         `json:"decided_at"`
	// Contact is the athlete's shared details: accepted requests only.
	Contact *athleteContactJSON `json:"contact"`
}

// Sent serves GET /api/contact-requests/sent: the coach's newest requests.
// Guard it with Roles(coach).
func (s *Service) Sent(w http.ResponseWriter, r *http.Request) {
	coach, _, ok := s.user(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	rows, err := s.db.Queries.CoachSentRequests(ctx, store.CoachSentRequestsParams{CoachID: coach, Limit: listCap})
	if err != nil {
		s.internal(w, r, "sent requests", err)
		return
	}
	// Cards only of athletes the coach may still see (card_visible): an
	// athlete who left the list, or was hidden or banned, shows as removed.
	ids := make([]pgtype.UUID, 0, len(rows))
	for _, row := range rows {
		if row.CardVisible {
			ids = append(ids, row.AthleteID)
		}
	}
	cards, err := s.profiles.CoachViews(ctx, ids)
	if err != nil {
		s.internal(w, r, "coach views", err)
		return
	}
	counts, err := s.db.Queries.CoachRequestCounts(ctx, coach)
	if err != nil {
		s.internal(w, r, "request counts", err)
		return
	}
	out := make([]sentJSON, 0, len(rows))
	for _, row := range rows {
		item := sentJSON{ID: row.ID.String(), Message: row.Message, State: string(row.State), CreatedAt: row.CreatedAt.Time.UTC(), DecidedAt: timePtr(row.DecidedAt)}
		if card, ok := cards[row.AthleteID]; ok {
			item.Athlete = &card
		}
		// The query joins the profile only when accepted; the state check
		// here is a second lock on the same door.
		if row.State == store.ContactRequestStateAccepted && (row.SharedEmail.Valid || row.SharedPhone.Valid || row.SharedNote.Valid) {
			item.Contact = &athleteContactJSON{row.SharedEmail.String, row.SharedPhone.String, row.SharedNote.String}
		}
		out = append(out, item)
	}
	httpjson.Write(w, http.StatusOK, map[string]any{
		"requests": out,
		"limits": map[string]int{
			"per_day": s.limits.PerDay, "max_pending": s.limits.MaxPending,
			"pending": int(counts.Pending), "last_day": int(counts.LastDay),
		},
	})
}

type coachContactJSON struct {
	Email string `json:"email"`
	Phone string `json:"phone"`
}

type inboxJSON struct {
	ID        string     `json:"id"`
	CoachName string     `json:"coach_name"`
	Message   string     `json:"message"`
	State     string     `json:"state"`
	CreatedAt time.Time  `json:"created_at"`
	DecidedAt *time.Time `json:"decided_at"`
	// Contact is the coach's shared details: accepted requests only.
	Contact *coachContactJSON `json:"contact"`
}

// Inbox serves GET /api/contact-requests/inbox: the athlete's newest
// requests and the number still pending. Guard it with Roles(athlete).
func (s *Service) Inbox(w http.ResponseWriter, r *http.Request) {
	athlete, _, ok := s.user(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	rows, err := s.db.Queries.AthleteInbox(ctx, store.AthleteInboxParams{AthleteID: athlete, Limit: listCap})
	if err != nil {
		s.internal(w, r, "inbox", err)
		return
	}
	pending, err := s.db.Queries.AthletePendingCount(ctx, athlete)
	if err != nil {
		s.internal(w, r, "pending count", err)
		return
	}
	out := make([]inboxJSON, 0, len(rows))
	for _, row := range rows {
		item := inboxJSON{ID: row.ID.String(), CoachName: row.CoachName, Message: row.Message, State: string(row.State), CreatedAt: row.CreatedAt.Time.UTC(), DecidedAt: timePtr(row.DecidedAt)}
		if row.State == store.ContactRequestStateAccepted && row.SharedEmail.Valid {
			item.Contact = &coachContactJSON{row.SharedEmail.String, row.SharedPhone.String}
		}
		out = append(out, item)
	}
	httpjson.Write(w, http.StatusOK, map[string]any{"requests": out, "pending": pending})
}

// ---------------------------------------------------------------- actions

// Accept, Decline and Withdraw serve POST /api/contact-requests/{id}/<action>.
// Guard Accept and Decline with Roles(athlete), Withdraw with Roles(coach).
func (s *Service) Accept(w http.ResponseWriter, r *http.Request)   { s.act(w, r, Accept) }
func (s *Service) Decline(w http.ResponseWriter, r *http.Request)  { s.act(w, r, Decline) }
func (s *Service) Withdraw(w http.ResponseWriter, r *http.Request) { s.act(w, r, Withdraw) }

// act changes a request the user is the right side of. Another user's
// request answers 404, like one that does not exist.
func (s *Service) act(w http.ResponseWriter, r *http.Request, a Action) {
	uid, sess, ok := s.user(w, r)
	if !ok {
		return
	}
	var id pgtype.UUID
	if raw := r.PathValue("id"); len(raw) != 36 || id.Scan(raw) != nil {
		writeRefusal(w, errNotFound)
		return
	}
	ctx := r.Context()
	from, err := s.db.Queries.GetRequestState(ctx, store.GetRequestStateParams{ID: id, UserID: uid})
	if errors.Is(err, pgx.ErrNoRows) {
		writeRefusal(w, errNotFound)
		return
	}
	if s.failed(w, r, "get request", err) {
		return
	}
	to, ok := Next(from, a)
	if !ok {
		writeRefusal(w, &refusal{http.StatusConflict, "not_pending", "This request is already " + string(from) + "."})
		return
	}
	// The update matches only this side's pending request: the right side
	// (the user's role is checked by the route, the id here) and no race.
	if a.Side() == CoachSide {
		_, err = s.db.Queries.CoachWithdraw(ctx, store.CoachWithdrawParams{ID: id, CoachID: uid})
	} else {
		_, err = s.db.Queries.AthleteDecide(ctx, store.AthleteDecideParams{State: to, ID: id, AthleteID: uid})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		// Not this side's request (a coach of it calling an athlete action
		// cannot happen: the route allows athletes only), or it changed
		// between the read and the update.
		writeRefusal(w, &refusal{http.StatusConflict, "not_pending", "This request changed. Reload the page."})
		return
	}
	if s.failed(w, r, string(a), err) {
		return
	}
	slog.InfoContext(ctx, "scouting: request "+string(to), "user", sess.User.ID, "request", id.String())
	httpjson.Write(w, http.StatusOK, map[string]string{"id": id.String(), "state": string(to)})
}

func timePtr(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	u := t.Time.UTC()
	return &u
}
