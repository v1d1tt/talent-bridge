// Package moderation serves reports and the admin's hide and ban (ADR 0005).
//
//	POST /api/reports                          signed in: report a profile, a coach or a contact request
//	GET  /api/admin/reports                    admin: the open reports, oldest first, with context
//	POST /api/admin/reports/{id}/dismiss       admin: close a report with no action
//	POST /api/admin/reports/{id}/hide          admin: hide the reported profile from the scouting list
//	POST /api/admin/reports/{id}/ban           admin: ban the reported user (signed out at once)
//	GET  /api/admin/moderation                 admin: hidden profiles, banned users, the audit log
//	POST /api/admin/users/{id}/unhide          admin: show a hidden profile again
//	POST /api/admin/users/{id}/unban           admin: let a banned user sign in again
//
// Every admin action writes one row to the append-only audit log
// (moderation_log), in the same transaction as the change.
package moderation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/v1d1tt/talent-bridge/internal/auth"
	"github.com/v1d1tt/talent-bridge/internal/database"
	"github.com/v1d1tt/talent-bridge/internal/profile"
	"github.com/v1d1tt/talent-bridge/internal/store"
)

const (
	// MaxDetails is the longest text a reporter may add.
	MaxDetails   = 500
	maxBodyBytes = 4 << 10
	queueCap     = 50  // open reports per queue page
	registerCap  = 100 // hidden profiles and banned users listed
	logCap       = 50  // newest audit log rows listed
)

// Reasons is the fixed reason list the owner approved on 2026-11-30. The
// database checks the same list.
var Reasons = []string{"impersonation", "harassment", "inappropriate", "minor_safety", "spam", "other"}

// Limits are the abuse limits per reporter.
type Limits struct {
	PerDay int // reports in any 24 hours
}

// DefaultLimits: 10 reports a day (owner, 2026-11-30).
var DefaultLimits = Limits{PerDay: 10}

// Service keeps the reports and runs the admin's actions.
type Service struct {
	db       *database.DB
	profiles *profile.Service
	limits   Limits

	// afterCount runs between counting a reporter's reports and inserting a
	// new one. Tests set it (export_test.go) to widen the race window.
	afterCount func()
}

// New returns the service.
func New(db *database.DB, profiles *profile.Service, limits Limits) *Service {
	return &Service{db: db, profiles: profiles, limits: limits}
}

// Disabled answers 503 on every route: the server has no database.
func Disabled() *Service { return &Service{} }

// refusal is a request the service refuses: HTTP code, a stable reason for
// the page, and plain English.
type refusal struct {
	code            int
	reason, message string
}

func (e *refusal) Error() string { return e.reason + ": " + e.message }

var (
	errNotFound = &refusal{http.StatusNotFound, "not_found", "There is no such profile, coach or request to report."}
	errAlready  = &refusal{http.StatusConflict, "already_reported", "You already reported this. The admin will review it."}
)

// ---------------------------------------------------------------- reports

// reportRequest is the body of POST /api/reports. For a profile, id is the
// athlete's id; for a coach or a contact request, it is the request's id
// (the athlete reports from their inbox).
type reportRequest struct {
	Target  string `json:"target"`
	ID      string `json:"id"`
	Reason  string `json:"reason"`
	Details string `json:"details"`
}

// Report serves POST /api/reports. Guard it with SignedIn. In one
// transaction, holding a per-reporter lock: the target must be one the
// reporter can see, there must be no open report of theirs on it, and they
// must be inside the limit.
func (s *Service) Report(w http.ResponseWriter, r *http.Request) {
	uid, sess, ok := s.user(w, r)
	if !ok {
		return
	}
	var req reportRequest
	if !decode(w, r, &req) {
		return
	}
	params, err := checkReport(uid, req)
	ctx := r.Context()
	var row store.CreateReportRow
	if err == nil {
		err = s.db.Tx(ctx, func(q *store.Queries) error {
			if err := q.LockReporter(ctx, uid); err != nil {
				return err
			}
			if err := s.resolveTarget(ctx, q, sess.User.Role, &params); err != nil {
				return err
			}
			open, err := q.OpenReportExists(ctx, store.OpenReportExistsParams{ReporterID: uid, TargetType: params.TargetType, TargetID: params.TargetID})
			if err != nil {
				return err
			}
			if open {
				return errAlready
			}
			n, err := q.ReporterCountLastDay(ctx, uid)
			if err != nil {
				return err
			}
			if s.afterCount != nil {
				s.afterCount()
			}
			if int(n) >= s.limits.PerDay {
				return &refusal{http.StatusTooManyRequests, "report_limit", "You can send " + strconv.Itoa(s.limits.PerDay) + " reports in 24 hours. Try again later."}
			}
			row, err = q.CreateReport(ctx, params)
			if isUniqueViolation(err) {
				return errAlready // the unique index is the second lock on the same door
			}
			return err
		})
	}
	if s.failed(w, r, "report", err) {
		return
	}
	slog.InfoContext(ctx, "moderation: report", "reporter", sess.User.ID, "report", row.ID.String(), "target", string(params.TargetType))
	writeJSON(w, http.StatusCreated, map[string]any{"id": row.ID.String(), "state": string(store.ReportStateOpen), "created_at": row.CreatedAt.Time.UTC()})
}

// checkReport reads the body. TargetID holds the id the reporter sent until
// resolveTarget replaces it with the reported thing's id.
func checkReport(reporter pgtype.UUID, req reportRequest) (store.CreateReportParams, error) {
	p := store.CreateReportParams{ReporterID: reporter}
	switch req.Target {
	case "profile", "coach", "contact_request":
		p.TargetType = store.ReportTarget(req.Target)
	default:
		return p, &refusal{http.StatusUnprocessableEntity, "bad_target", "Report a profile, a coach or a contact request."}
	}
	if !slices.Contains(Reasons, req.Reason) {
		return p, &refusal{http.StatusUnprocessableEntity, "bad_reason", "Pick a reason from the list."}
	}
	p.Reason = req.Reason
	p.Details = trimLines(req.Details)
	if !profile.PlainText(p.Details, 0, MaxDetails, true) {
		return p, &refusal{http.StatusUnprocessableEntity, "bad_details", fmt.Sprintf("Write up to %d characters, in plain text.", MaxDetails)}
	}
	if len(req.ID) != 36 || p.TargetID.Scan(req.ID) != nil {
		return p, errNotFound
	}
	return p, nil
}

// resolveTarget checks that the reporter may report the target and fills in
// what the report is about. A target the reporter cannot see answers 404,
// the same as one that does not exist.
//
//	profile:          a coach, about an athlete in the scouting list or one they sent a request to
//	coach:            the athlete of a request, about the coach who sent it
//	contact_request:  the athlete of a request, about its message (subject: the coach)
func (s *Service) resolveTarget(ctx context.Context, q *store.Queries, role auth.Role, p *store.CreateReportParams) error {
	switch p.TargetType {
	case store.ReportTargetProfile:
		if role != auth.RoleCoach {
			return errNotFound
		}
		id, err := q.ReportableProfile(ctx, store.ReportableProfileParams{AthleteID: p.TargetID, CoachID: p.ReporterID})
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		p.SubjectID = id
	default: // coach, contact_request
		if role != auth.RoleAthlete {
			return errNotFound
		}
		req, err := q.ReportableRequest(ctx, store.ReportableRequestParams{ID: p.TargetID, AthleteID: p.ReporterID})
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		p.SubjectID, p.RequestID = req.CoachID, req.ID
		if p.TargetType == store.ReportTargetCoach {
			p.TargetID = req.CoachID // one open report per coach, whichever request it came from
		}
	}
	if p.SubjectID == p.ReporterID {
		return errNotFound
	}
	return nil
}

// ---------------------------------------------------------------- helpers

// user returns the signed-in user's id. Guard puts the session there.
func (s *Service) user(w http.ResponseWriter, r *http.Request) (pgtype.UUID, *auth.Session, bool) {
	var uid pgtype.UUID
	if s.db == nil {
		writeRefusal(w, &refusal{http.StatusServiceUnavailable, "unavailable", ""})
		return uid, nil, false
	}
	sess, ok := auth.SessionFrom(r.Context())
	if !ok || uid.Scan(sess.User.ID) != nil {
		writeRefusal(w, &refusal{http.StatusInternalServerError, "internal", ""})
		return uid, nil, false
	}
	return uid, sess, true
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeRefusal(w, &refusal{http.StatusRequestEntityTooLarge, "too_large", "The request is too large."})
		} else {
			writeRefusal(w, &refusal{http.StatusBadRequest, "bad_json", "The request is not valid JSON for this endpoint."})
		}
		return false
	}
	return true
}

// failed writes the answer for a non-nil err and reports whether it did.
func (s *Service) failed(w http.ResponseWriter, r *http.Request, what string, err error) bool {
	if err == nil {
		return false
	}
	var rf *refusal
	if errors.As(err, &rf) {
		writeRefusal(w, rf)
		return true
	}
	if errors.Is(err, context.Canceled) {
		return true // the browser went away
	}
	slog.ErrorContext(r.Context(), "moderation: "+what, "err", err)
	writeRefusal(w, &refusal{http.StatusInternalServerError, "internal", ""})
	return true
}

func isUniqueViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeRefusal(w http.ResponseWriter, rf *refusal) {
	body := map[string]string{"error": rf.reason}
	if rf.message != "" {
		body["message"] = rf.message
	}
	writeJSON(w, rf.code, body)
}

// trimLines trims each line's end and the whole text, and makes line ends \n.
func trimLines(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}
