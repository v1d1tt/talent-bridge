package moderation

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/v1d1tt/talent-bridge/internal/httpjson"
	"github.com/v1d1tt/talent-bridge/internal/profile"
	"github.com/v1d1tt/talent-bridge/internal/store"
)

var (
	errNoReport = &refusal{http.StatusNotFound, "not_found", "There is no open report with this id. Reload the page."}
	errNotHide  = &refusal{http.StatusUnprocessableEntity, "not_a_profile", "Only a profile report can hide a profile. Ban the user or dismiss the report."}
	errAdmin    = &refusal{http.StatusConflict, "cannot_ban_admin", "An admin cannot be banned."}
)

// ---------------------------------------------------------------- the queue

type userJSON struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Role  *string `json:"role"`
	Email string  `json:"email,omitempty"` // the subject's only: the admin identifies the account
}

type subjectJSON struct {
	userJSON
	Banned     bool `json:"banned"`
	Hidden     bool `json:"hidden"`      // the subject's profile is hidden
	HasProfile bool `json:"has_profile"` // only an athlete with a profile can be hidden
	OpenOnUser int  `json:"open_reports"`
}

type requestJSON struct {
	ID        string    `json:"id"`
	Message   string    `json:"message"`
	State     string    `json:"state"`
	CreatedAt time.Time `json:"created_at"`
}

// queueJSON is one open report with its context. Details and the request
// message are untrusted text: the page shows them as text only.
type queueJSON struct {
	ID         string             `json:"id"`
	TargetType string             `json:"target_type"`
	Reason     string             `json:"reason"`
	Details    string             `json:"details"`
	CreatedAt  time.Time          `json:"created_at"`
	Reporter   userJSON           `json:"reporter"`
	Subject    subjectJSON        `json:"subject"`
	Request    *requestJSON       `json:"request"` // the request a coach or request report came from
	Profile    *profile.CoachView `json:"profile"` // the reported card: profile reports only
}

// Queue serves GET /api/admin/reports[?after=<report id>]: one page of open
// reports, oldest first, and the number open. Guard it with Roles(admin).
func (s *Service) Queue(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.user(w, r); !ok {
		return
	}
	ctx := r.Context()
	params := store.OpenReportsParams{RowLimit: queueCap + 1} // one more: is there a next page?
	if raw := r.URL.Query().Get("after"); raw != "" {
		if len(raw) != 36 || params.After.Scan(raw) != nil {
			writeRefusal(w, &refusal{http.StatusBadRequest, "bad_cursor", "The page link is not valid. Start from the first page."})
			return
		}
	}
	rows, err := s.db.Queries.OpenReports(ctx, params)
	if s.failed(w, r, "open reports", err) {
		return
	}
	var next *string
	if len(rows) > queueCap {
		rows = rows[:queueCap]
		id := rows[queueCap-1].ID.String()
		next = &id
	}
	open, err := s.db.Queries.OpenReportCount(ctx)
	if s.failed(w, r, "open report count", err) {
		return
	}
	var athletes []pgtype.UUID
	for _, row := range rows {
		if row.TargetType == store.ReportTargetProfile {
			athletes = append(athletes, row.SubjectID)
		}
	}
	cards, err := s.profiles.CoachViews(ctx, athletes)
	if s.failed(w, r, "profile cards", err) {
		return
	}
	out := make([]queueJSON, 0, len(rows))
	for _, row := range rows {
		item := queueJSON{
			ID: row.ID.String(), TargetType: string(row.TargetType), Reason: row.Reason, Details: row.Details,
			CreatedAt: row.CreatedAt.Time.UTC(),
			Reporter:  userJSON{ID: row.ReporterID.String(), Name: row.ReporterName, Role: role(row.ReporterRole)},
			Subject: subjectJSON{
				userJSON:   userJSON{ID: row.SubjectID.String(), Name: row.SubjectName, Role: role(row.SubjectRole), Email: row.SubjectEmail},
				Banned:     row.SubjectBannedAt.Valid,
				Hidden:     row.SubjectHiddenAt.Valid,
				HasProfile: row.SubjectHasProfile,
				OpenOnUser: int(row.OpenOnSubject),
			},
		}
		if row.RequestID.Valid {
			item.Request = &requestJSON{row.RequestID.String(), row.RequestMessage.String, string(row.RequestState.ContactRequestState), row.RequestCreatedAt.Time.UTC()}
		}
		if row.TargetType == store.ReportTargetProfile {
			if card, ok := cards[row.SubjectID]; ok {
				item.Profile = &card
			}
		}
		out = append(out, item)
	}
	httpjson.Write(w, http.StatusOK, map[string]any{"reports": out, "open": open, "next": next})
}

// ---------------------------------------------------------------- actions

// Dismiss, Hide and Ban serve POST /api/admin/reports/{id}/<action>. Guard
// them with Roles(admin).
func (s *Service) Dismiss(w http.ResponseWriter, r *http.Request) {
	s.act(w, r, store.ModerationActionDismiss)
}
func (s *Service) Hide(w http.ResponseWriter, r *http.Request) {
	s.act(w, r, store.ModerationActionHide)
}
func (s *Service) Ban(w http.ResponseWriter, r *http.Request) { s.act(w, r, store.ModerationActionBan) }

// act runs one admin action on an open report, in one transaction with the
// report locked: the change, the report's new state and the audit log row.
//
//	dismiss: this report only -> dismissed
//	hide:    the subject's profile leaves the scouting list; every open
//	         profile report on the subject -> actioned
//	ban:     the subject cannot sign in, their auth sessions are deleted,
//	         their pending contact requests are withdrawn; every open
//	         report on the subject -> actioned
func (s *Service) act(w http.ResponseWriter, r *http.Request, action store.ModerationAction) {
	admin, sess, ok := s.user(w, r)
	if !ok {
		return
	}
	var id pgtype.UUID
	if raw := r.PathValue("id"); len(raw) != 36 || id.Scan(raw) != nil {
		writeRefusal(w, errNoReport)
		return
	}
	ctx := r.Context()
	var subject pgtype.UUID
	err := s.db.Tx(ctx, func(q *store.Queries) error {
		rep, err := q.GetOpenReport(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoReport
		}
		if err != nil {
			return err
		}
		subject = rep.SubjectID
		to, ok := Next(store.ReportStateOpen, action) // GetOpenReport found it open
		if !ok {
			return errNoReport
		}
		switch action {
		case store.ModerationActionDismiss:
			err = q.ResolveReport(ctx, store.ResolveReportParams{State: to, AdminID: admin, ID: id})
		case store.ModerationActionHide:
			err = hide(ctx, q, admin, rep, to)
		case store.ModerationActionBan:
			err = ban(ctx, q, admin, rep, to)
		}
		if err != nil {
			return err
		}
		return q.LogModeration(ctx, store.LogModerationParams{AdminID: admin, Action: action, SubjectID: subject, ReportID: id})
	})
	if s.failed(w, r, string(action), err) {
		return
	}
	slog.InfoContext(ctx, "moderation: "+string(action), "admin", sess.User.ID, "report", id.String(), "subject", subject.String())
	httpjson.Write(w, http.StatusOK, map[string]string{"report": id.String(), "action": string(action), "subject": subject.String()})
}

func hide(ctx context.Context, q *store.Queries, admin pgtype.UUID, rep store.GetOpenReportRow, to store.ReportState) error {
	if rep.TargetType != store.ReportTargetProfile {
		return errNotHide
	}
	// No profile row (the athlete deleted it) is fine: the log row makes a
	// re-saved profile start hidden (UpsertProfile).
	if _, err := q.HideProfile(ctx, rep.SubjectID); err != nil {
		return err
	}
	_, err := q.ResolveSubjectReports(ctx, store.ResolveSubjectReportsParams{
		State: to, AdminID: admin, SubjectID: rep.SubjectID,
		TargetType: store.NullReportTarget{ReportTarget: store.ReportTargetProfile, Valid: true},
	})
	return err
}

func ban(ctx context.Context, q *store.Queries, admin pgtype.UUID, rep store.GetOpenReportRow, to store.ReportState) error {
	if rep.SubjectRole.Valid && rep.SubjectRole.UserRole == store.UserRoleAdmin {
		return errAdmin
	}
	if !rep.SubjectBannedAt.Valid { // already banned (an earlier report): only the rest below
		n, err := q.BanSubject(ctx, rep.SubjectID)
		if err != nil {
			return err
		}
		if n == 0 {
			return errAdmin // the query never bans an admin
		}
	}
	// Signed out everywhere now; Guard and sign-in also refuse a banned user.
	err := q.DeleteUserAuthSessions(ctx, rep.SubjectID)
	if err != nil {
		return err
	}
	if _, err := q.WithdrawCoachPending(ctx, rep.SubjectID); err != nil {
		return err
	}
	_, err = q.ResolveSubjectReports(ctx, store.ResolveSubjectReportsParams{State: to, AdminID: admin, SubjectID: rep.SubjectID})
	return err
}

// Unhide and Unban serve POST /api/admin/users/{id}/<action>. Guard them
// with Roles(admin). A user who is not hidden (not banned) answers 404.
func (s *Service) Unhide(w http.ResponseWriter, r *http.Request) {
	s.undo(w, r, store.ModerationActionUnhide)
}
func (s *Service) Unban(w http.ResponseWriter, r *http.Request) {
	s.undo(w, r, store.ModerationActionUnban)
}

func (s *Service) undo(w http.ResponseWriter, r *http.Request, action store.ModerationAction) {
	admin, sess, ok := s.user(w, r)
	if !ok {
		return
	}
	var uid pgtype.UUID
	notFound := &refusal{http.StatusNotFound, "not_found", "This user is not hidden or banned now. Reload the page."}
	if raw := r.PathValue("id"); len(raw) != 36 || uid.Scan(raw) != nil {
		writeRefusal(w, notFound)
		return
	}
	ctx := r.Context()
	err := s.db.Tx(ctx, func(q *store.Queries) error {
		var n int64
		var err error
		if action == store.ModerationActionUnhide {
			n, err = q.UnhideProfile(ctx, uid)
		} else {
			n, err = q.UnbanUser(ctx, uid)
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return notFound
		}
		return q.LogModeration(ctx, store.LogModerationParams{AdminID: admin, Action: action, SubjectID: uid})
	})
	if s.failed(w, r, string(action), err) {
		return
	}
	slog.InfoContext(ctx, "moderation: "+string(action), "admin", sess.User.ID, "subject", uid.String())
	httpjson.Write(w, http.StatusOK, map[string]string{"action": string(action), "subject": uid.String()})
}

// ---------------------------------------------------------------- the register

type hiddenJSON struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Email    string    `json:"email"`
	HiddenAt time.Time `json:"hidden_at"`
}

type bannedJSON struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Email    string    `json:"email"`
	Role     *string   `json:"role"`
	BannedAt time.Time `json:"banned_at"`
}

type logUserJSON struct {
	ID   string `json:"id"`
	Name string `json:"name"` // empty when the user no longer exists
}

type logJSON struct {
	ID       int64       `json:"id"`
	Action   string      `json:"action"`
	At       time.Time   `json:"at"`
	Admin    logUserJSON `json:"admin"`
	Subject  logUserJSON `json:"subject"`
	ReportID *string     `json:"report_id"`
}

// Register serves GET /api/admin/moderation: hidden profiles, banned users
// and the newest audit log rows. Guard it with Roles(admin).
func (s *Service) Register(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.user(w, r); !ok {
		return
	}
	ctx := r.Context()
	q := s.db.Queries
	hiddenRows, err := q.HiddenProfiles(ctx, registerCap)
	if s.failed(w, r, "hidden profiles", err) {
		return
	}
	bannedRows, err := q.BannedUsers(ctx, registerCap)
	if s.failed(w, r, "banned users", err) {
		return
	}
	logRows, err := q.ModerationLog(ctx, logCap)
	if s.failed(w, r, "moderation log", err) {
		return
	}
	hidden := make([]hiddenJSON, 0, len(hiddenRows))
	for _, h := range hiddenRows {
		hidden = append(hidden, hiddenJSON{h.UserID.String(), h.DisplayName, h.Email, h.HiddenAt.Time.UTC()})
	}
	banned := make([]bannedJSON, 0, len(bannedRows))
	for _, b := range bannedRows {
		banned = append(banned, bannedJSON{b.ID.String(), b.DisplayName, b.Email, role(b.Role), b.BannedAt.Time.UTC()})
	}
	entries := make([]logJSON, 0, len(logRows))
	for _, l := range logRows {
		e := logJSON{
			ID: l.ID, Action: string(l.Action), At: l.CreatedAt.Time.UTC(),
			Admin:   logUserJSON{l.AdminID.String(), l.AdminName.String},
			Subject: logUserJSON{l.SubjectID.String(), l.SubjectName.String},
		}
		if l.ReportID.Valid {
			rid := l.ReportID.String()
			e.ReportID = &rid
		}
		entries = append(entries, e)
	}
	httpjson.Write(w, http.StatusOK, map[string]any{"hidden": hidden, "banned": banned, "log": entries})
}

func role(r store.NullUserRole) *string {
	if !r.Valid {
		return nil
	}
	s := string(r.UserRole)
	return &s
}
