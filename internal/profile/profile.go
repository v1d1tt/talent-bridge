// Package profile serves the athlete's own profile: the public card a coach
// may see, the contact details shared only after an accepted contact
// request, the discoverable setting and guardian consent (ADR 0005).
//
//	GET    /api/profile                    athlete: own profile, key frames to choose from, the lists
//	PUT    /api/profile                    athlete: save the details (not discoverable)
//	PUT    /api/profile/discoverable       athlete: turn discoverable on or off
//	POST   /api/profile/guardian-consent   athlete: record guardian consent
//	DELETE /api/profile/guardian-consent   athlete: withdraw it (discoverable turns off under 18)
//	GET    /api/profile/preview            athlete: own card as a coach sees it (CoachView)
//	DELETE /api/profile                    athlete: delete the profile (analyses stay)
//
// No route takes a user id: every route works on the signed-in athlete's
// own profile, so one athlete cannot read or change another's.
package profile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/mail"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/v1d1tt/talent-bridge/internal/auth"
	"github.com/v1d1tt/talent-bridge/internal/blob"
	"github.com/v1d1tt/talent-bridge/internal/database"
	"github.com/v1d1tt/talent-bridge/internal/store"
)

// Limits.
const (
	MaxDisplayName = 40
	MaxBio         = 500
	MaxNote        = 200
	MaxEmail       = 254
	MaxKeyFrames   = 6 // key frames on the profile card
	maxBodyBytes   = 16 << 10
)

// Service holds the database and the key frame store (nil: key frames off).
type Service struct {
	db    *database.DB
	blobs *blob.Store
}

// New returns the service. blobs may be nil.
func New(db *database.DB, blobs *blob.Store) *Service { return &Service{db: db, blobs: blobs} }

// Disabled answers 503 on every route: the server has no database.
func Disabled() *Service { return &Service{} }

// refusal is a request the service refuses: HTTP code, a stable reason for
// the page, and plain English.
type refusal struct {
	code            int
	reason, message string
}

func (e *refusal) Error() string { return e.reason + ": " + e.message }

func refuse(reason, format string, a ...any) *refusal {
	return &refusal{http.StatusUnprocessableEntity, reason, fmt.Sprintf(format, a...)}
}

var errSaveFirst = &refusal{http.StatusConflict, "save_first", "Save your profile first."}

// ---------------------------------------------------------------- reading

type contactJSON struct {
	Email string `json:"email"`
	Phone string `json:"phone"`
	Note  string `json:"note"`
}

type consentJSON struct {
	GuardianEmail string    `json:"guardian_email"`
	ConsentedAt   time.Time `json:"consented_at"`
}

type choiceJSON struct {
	ID         string    `json:"id"`
	AnalysisID string    `json:"analysis_id"`
	AnalysisAt time.Time `json:"analysis_created_at"`
	URL        string    `json:"url"`
}

type ageBandJSON struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Under18 bool   `json:"under_18"`
}

type regionJSON struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Kind string `json:"kind"` // state | union_territory | outside_india
}

// ownJSON is the athlete's own view. It holds the private part too, so it
// is sent only to the athlete; coaches get CoachView.
type ownJSON struct {
	Saved        bool    `json:"saved"`
	DisplayName  string  `json:"display_name"`
	AgeBand      *string `json:"age_band"`
	Region       *string `json:"region"`
	Handedness   *string `json:"handedness"`
	Bio          string  `json:"bio"`
	Discoverable bool    `json:"discoverable"`
	// Hidden is true when the admin hid the profile from the scouting list
	// (slice 11). The athlete is told; discoverable does not undo it.
	Hidden      bool         `json:"hidden"`
	Contact     contactJSON  `json:"contact"`
	KeyFrameIDs []string     `json:"key_frame_ids"`
	Consent     *consentJSON `json:"guardian_consent"`
	// ConsentNeeded is true when the saved age band is under 18.
	ConsentNeeded bool         `json:"consent_needed"`
	KeyFramesOn   bool         `json:"key_frames_on"`
	Choices       []choiceJSON `json:"key_frame_choices"`
	Options       struct {
		AgeBands []ageBandJSON `json:"age_bands"`
		Regions  []regionJSON  `json:"regions"`
	} `json:"options"`
}

// Get serves GET /api/profile. Guard it with Roles(athlete).
func (s *Service) Get(w http.ResponseWriter, r *http.Request) {
	uid, sess, ok := s.athlete(w, r)
	if ok {
		s.writeOwn(w, r, uid, sess)
	}
}

func (s *Service) writeOwn(w http.ResponseWriter, r *http.Request, uid pgtype.UUID, sess *auth.Session) {
	ctx := r.Context()
	q := s.db.Queries
	out := ownJSON{DisplayName: firstRunes(strings.TrimSpace(sess.User.DisplayName), MaxDisplayName), KeyFrameIDs: []string{}, Choices: []choiceJSON{}, KeyFramesOn: s.blobs != nil}

	bands, err := q.ListAgeBands(ctx)
	if err != nil {
		s.internal(w, r, "list age bands", err)
		return
	}
	regions, err := q.ListRegions(ctx)
	if err != nil {
		s.internal(w, r, "list regions", err)
		return
	}
	for _, b := range bands {
		out.Options.AgeBands = append(out.Options.AgeBands, ageBandJSON{b.Code, b.Name, b.Under18})
	}
	for _, x := range regions {
		out.Options.Regions = append(out.Options.Regions, regionJSON{x.Code, x.Name, string(x.Kind)})
	}

	p, err := q.GetOwnProfile(ctx, uid)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		// Not saved yet: the Google name is only a suggestion.
	case err != nil:
		s.internal(w, r, "get profile", err)
		return
	default:
		out.Saved = true
		out.DisplayName, out.Bio, out.Discoverable, out.Hidden = p.DisplayName, p.Bio, p.Discoverable, p.HiddenAt.Valid
		out.AgeBand, out.Region = textPtr(p.AgeBand), textPtr(p.Region)
		if p.Handedness.Valid {
			h := string(p.Handedness.Handedness)
			out.Handedness = &h
		}
		out.Contact = contactJSON{p.ContactEmail.String, p.ContactPhone.String, p.ContactNote.String}
		out.ConsentNeeded = p.AgeBand.Valid && under18(bands, p.AgeBand.String)
		ids, err := q.ListProfileKeyFrameIDs(ctx, uid)
		if err != nil {
			s.internal(w, r, "list profile key frames", err)
			return
		}
		for _, id := range ids {
			out.KeyFrameIDs = append(out.KeyFrameIDs, id.String())
		}
		c, err := q.GetGuardianConsent(ctx, uid)
		if err == nil {
			out.Consent = &consentJSON{c.GuardianEmail, c.ConsentedAt.Time.UTC()}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			s.internal(w, r, "get guardian consent", err)
			return
		}
	}

	if s.blobs != nil {
		frames, err := q.ListOwnUploadedKeyFrames(ctx, uid)
		if err != nil {
			s.internal(w, r, "list key frames", err)
			return
		}
		for _, k := range frames {
			u, err := s.blobs.ReadURL(ctx, k.ObjectPath)
			if err != nil {
				s.internal(w, r, "sign read URL", err)
				return
			}
			out.Choices = append(out.Choices, choiceJSON{k.ID.String(), k.AnalysisID.String(), k.AnalysisCreatedAt.Time.UTC(), u})
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// Preview serves GET /api/profile/preview: the athlete's own card, built
// exactly as a coach will get it.
func (s *Service) Preview(w http.ResponseWriter, r *http.Request) {
	uid, _, ok := s.athlete(w, r)
	if !ok {
		return
	}
	v, err := s.CoachView(r.Context(), uid)
	if errors.Is(err, ErrNoProfile) {
		writeRefusal(w, errSaveFirst)
		return
	}
	if err != nil {
		s.internal(w, r, "coach view", err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// ---------------------------------------------------------------- saving

// saveRequest is the body of PUT /api/profile. Empty strings mean "not
// given". Unknown fields are refused, so discoverable cannot ride along.
type saveRequest struct {
	DisplayName string      `json:"display_name"`
	AgeBand     string      `json:"age_band"`
	Region      string      `json:"region"`
	Handedness  string      `json:"handedness"`
	Bio         string      `json:"bio"`
	Contact     contactJSON `json:"contact"`
	KeyFrameIDs []string    `json:"key_frame_ids"`
}

// Save serves PUT /api/profile. Guard it with Roles(athlete).
func (s *Service) Save(w http.ResponseWriter, r *http.Request) {
	uid, sess, ok := s.athlete(w, r)
	if !ok {
		return
	}
	var req saveRequest
	if !decode(w, r, &req) {
		return
	}
	ctx := r.Context()
	params, keyFrames, err := s.check(ctx, uid, req)
	if err == nil {
		err = s.db.Tx(ctx, func(q *store.Queries) error {
			old, err := q.LockOwnProfile(ctx, uid)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if old.Discoverable { // the new details must still allow discoverable
				if err := s.allowDiscoverable(ctx, q, uid, params.AgeBand, params.ContactPhone); err != nil {
					return err
				}
			}
			if err := q.UpsertProfile(ctx, params); err != nil {
				return err
			}
			if err := q.DeleteProfileKeyFrames(ctx, uid); err != nil {
				return err
			}
			for i, id := range keyFrames {
				if err := q.AddProfileKeyFrame(ctx, store.AddProfileKeyFrameParams{UserID: uid, KeyFrameID: id, Position: int16(i)}); err != nil {
					return err
				}
			}
			return nil
		})
	}
	if s.failed(w, r, "save profile", err) {
		return
	}
	slog.InfoContext(ctx, "profile: saved", "user", sess.User.ID, "key_frames", len(keyFrames))
	s.writeOwn(w, r, uid, sess)
}

// check validates a save request and turns it into query parameters.
func (s *Service) check(ctx context.Context, uid pgtype.UUID, req saveRequest) (store.UpsertProfileParams, []pgtype.UUID, error) {
	p := store.UpsertProfileParams{UserID: uid}
	p.DisplayName = strings.TrimSpace(req.DisplayName)
	if !plainText(p.DisplayName, 1, MaxDisplayName, false) {
		return p, nil, refuse("bad_display_name", "Give a display name: 1 to %d characters, on one line.", MaxDisplayName)
	}
	p.Bio = strings.TrimSpace(strings.ReplaceAll(req.Bio, "\r\n", "\n"))
	if !plainText(p.Bio, 0, MaxBio, true) {
		return p, nil, refuse("bad_bio", "The bio may have up to %d characters of plain text.", MaxBio)
	}
	if req.AgeBand != "" {
		bands, err := s.db.Queries.ListAgeBands(ctx)
		if err != nil {
			return p, nil, err
		}
		if !slices.ContainsFunc(bands, func(b store.AgeBand) bool { return b.Code == req.AgeBand }) {
			return p, nil, refuse("bad_age_band", "Pick an age band from the list.")
		}
		p.AgeBand = text(req.AgeBand)
	}
	if req.Region != "" {
		regions, err := s.db.Queries.ListRegions(ctx)
		if err != nil {
			return p, nil, err
		}
		if !slices.ContainsFunc(regions, func(x store.Region) bool { return x.Code == req.Region }) {
			return p, nil, refuse("bad_region", "Pick a region from the list.")
		}
		p.Region = text(req.Region)
	}
	switch req.Handedness {
	case "":
	case string(store.HandednessRight), string(store.HandednessLeft):
		p.Handedness = store.NullHandedness{Handedness: store.Handedness(req.Handedness), Valid: true}
	default:
		return p, nil, refuse("bad_handedness", "Handedness must be right or left.")
	}

	if e := strings.TrimSpace(req.Contact.Email); e != "" {
		if !validEmail(e) {
			return p, nil, refuse("bad_email", "The contact email is not a valid email address.")
		}
		p.ContactEmail = text(e)
	}
	if ph := strings.TrimSpace(req.Contact.Phone); ph != "" {
		n, ok := normalPhone(ph)
		if !ok {
			return p, nil, refuse("bad_phone", "Give the phone number with 8 to 15 digits, for example +91 98765 43210.")
		}
		p.ContactPhone = text(n)
	}
	if note := strings.TrimSpace(req.Contact.Note); note != "" {
		if !plainText(note, 1, MaxNote, false) {
			return p, nil, refuse("bad_note", "The note may have up to %d characters, on one line.", MaxNote)
		}
		p.ContactNote = text(note)
	}

	if len(req.KeyFrameIDs) > MaxKeyFrames {
		return p, nil, refuse("bad_key_frames", "Choose up to %d key frames.", MaxKeyFrames)
	}
	ids := make([]pgtype.UUID, 0, len(req.KeyFrameIDs))
	for _, raw := range req.KeyFrameIDs {
		var id pgtype.UUID
		if len(raw) != 36 || id.Scan(raw) != nil || slices.Contains(ids, id) {
			return p, nil, refuse("bad_key_frames", "Choose each key frame once, from your own analyses.")
		}
		ids = append(ids, id)
	}
	if len(ids) > 0 {
		n, err := s.db.Queries.CountOwnUploadedKeyFrames(ctx, store.CountOwnUploadedKeyFramesParams{UserID: uid, Ids: ids})
		if err != nil {
			return p, nil, err
		}
		if n != int64(len(ids)) { // someone else's, not uploaded, or not there
			return p, nil, refuse("bad_key_frames", "Choose each key frame once, from your own analyses.")
		}
	}
	return p, ids, nil
}

// allowDiscoverable is the rule for discoverable to be on (ADR 0005): a
// known age band, a phone for an accepted coach, and, under 18, guardian
// consent. q must run in a transaction that holds the profile row lock.
func (s *Service) allowDiscoverable(ctx context.Context, q *store.Queries, uid pgtype.UUID, ageBand, phone pgtype.Text) error {
	if !ageBand.Valid {
		return refuse("age_band_required", "Pick your age band before you turn discoverable on.")
	}
	if !phone.Valid {
		return refuse("phone_required", "Give a phone number before you turn discoverable on. Coaches see it only after you accept their contact request.")
	}
	bands, err := q.ListAgeBands(ctx)
	if err != nil {
		return err
	}
	if !under18(bands, ageBand.String) {
		return nil
	}
	_, err = q.GetGuardianConsent(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return refuse("consent_required", "You are under 18, so a parent or guardian must agree before coaches can find you. Record their consent first.")
	}
	return err
}

// SetDiscoverable serves PUT /api/profile/discoverable. Turning it off is
// always allowed; turning it on follows allowDiscoverable.
func (s *Service) SetDiscoverable(w http.ResponseWriter, r *http.Request) {
	uid, sess, ok := s.athlete(w, r)
	if !ok {
		return
	}
	var req struct {
		Discoverable *bool `json:"discoverable"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Discoverable == nil {
		writeRefusal(w, refuse("bad_discoverable", "Send discoverable: true or false."))
		return
	}
	ctx := r.Context()
	on := *req.Discoverable
	err := s.db.Tx(ctx, func(q *store.Queries) error {
		p, err := q.LockOwnProfile(ctx, uid)
		if errors.Is(err, pgx.ErrNoRows) {
			if !on {
				return nil // off already: nothing is saved, nobody can find it
			}
			return errSaveFirst
		}
		if err != nil {
			return err
		}
		if on {
			if err := s.allowDiscoverable(ctx, q, uid, p.AgeBand, p.ContactPhone); err != nil {
				return err
			}
		}
		return q.SetDiscoverable(ctx, store.SetDiscoverableParams{UserID: uid, Discoverable: on})
	})
	if s.failed(w, r, "set discoverable", err) {
		return
	}
	slog.InfoContext(ctx, "profile: discoverable", "user", sess.User.ID, "on", on)
	s.writeOwn(w, r, uid, sess)
}

// GiveConsent serves POST /api/profile/guardian-consent: the tick and the
// guardian's email, recorded with the time.
func (s *Service) GiveConsent(w http.ResponseWriter, r *http.Request) {
	uid, sess, ok := s.athlete(w, r)
	if !ok {
		return
	}
	var req struct {
		Agreed        bool   `json:"agreed"`
		GuardianEmail string `json:"guardian_email"`
	}
	if !decode(w, r, &req) {
		return
	}
	email := strings.TrimSpace(req.GuardianEmail)
	var err error
	switch {
	case !req.Agreed:
		err = refuse("not_agreed", "Tick the box to confirm that your parent or guardian agrees.")
	case !validEmail(email):
		err = refuse("bad_guardian_email", "Give your parent's or guardian's email address.")
	case strings.EqualFold(email, sess.User.Email):
		err = refuse("guardian_is_you", "That is your own email. Give your parent's or guardian's email address.")
	}
	ctx := r.Context()
	if err == nil {
		err = s.db.Tx(ctx, func(q *store.Queries) error {
			if _, err := q.LockOwnProfile(ctx, uid); errors.Is(err, pgx.ErrNoRows) {
				return errSaveFirst
			} else if err != nil {
				return err
			}
			_, err := q.UpsertGuardianConsent(ctx, store.UpsertGuardianConsentParams{UserID: uid, GuardianEmail: email})
			return err
		})
	}
	if s.failed(w, r, "give consent", err) {
		return
	}
	slog.InfoContext(ctx, "profile: guardian consent recorded", "user", sess.User.ID)
	s.writeOwn(w, r, uid, sess)
}

// WithdrawConsent serves DELETE /api/profile/guardian-consent. Under 18,
// discoverable turns off in the same transaction.
func (s *Service) WithdrawConsent(w http.ResponseWriter, r *http.Request) {
	uid, sess, ok := s.athlete(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	err := s.db.Tx(ctx, func(q *store.Queries) error {
		p, err := q.LockOwnProfile(ctx, uid)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // no profile, so no consent either
		}
		if err != nil {
			return err
		}
		if err := q.DeleteGuardianConsent(ctx, uid); err != nil {
			return err
		}
		bands, err := q.ListAgeBands(ctx)
		if err != nil {
			return err
		}
		if p.Discoverable && (!p.AgeBand.Valid || under18(bands, p.AgeBand.String)) {
			return q.SetDiscoverable(ctx, store.SetDiscoverableParams{UserID: uid, Discoverable: false})
		}
		return nil
	})
	if s.failed(w, r, "withdraw consent", err) {
		return
	}
	slog.InfoContext(ctx, "profile: guardian consent withdrawn", "user", sess.User.ID)
	s.writeOwn(w, r, uid, sess)
}

// Delete serves DELETE /api/profile: the athlete removes their profile.
// The card, contact details, key frame picks and guardian consent go in one
// statement; the analyses stay. It answers with the empty, unsaved profile.
func (s *Service) Delete(w http.ResponseWriter, r *http.Request) {
	uid, sess, ok := s.athlete(w, r)
	if !ok {
		return
	}
	n, err := s.db.Queries.DeleteOwnProfile(r.Context(), uid)
	if s.failed(w, r, "delete profile", err) {
		return
	}
	slog.InfoContext(r.Context(), "profile: deleted", "user", sess.User.ID, "existed", n > 0)
	s.writeOwn(w, r, uid, sess)
}

// ---------------------------------------------------------------- helpers

// athlete returns the signed-in user's id. Guard puts the session there.
func (s *Service) athlete(w http.ResponseWriter, r *http.Request) (pgtype.UUID, *auth.Session, bool) {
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
	s.internal(w, r, what, err)
	return true
}

func (s *Service) internal(w http.ResponseWriter, r *http.Request, what string, err error) {
	if errors.Is(err, context.Canceled) {
		return // the browser went away
	}
	slog.ErrorContext(r.Context(), "profile: "+what, "err", err)
	writeRefusal(w, &refusal{http.StatusInternalServerError, "internal", ""})
}

func under18(bands []store.AgeBand, code string) bool {
	for _, b := range bands {
		if b.Code == code {
			return b.Under18
		}
	}
	return true // an unknown band is treated as the stricter case
}

// PlainText, ValidEmail and NormalPhone are the profile's text checks, for
// other packages that take the same kinds of input (contact requests).
func PlainText(s string, minLen, maxLen int, multiline bool) bool {
	return plainText(s, minLen, maxLen, multiline)
}

// ValidEmail: see validEmail.
func ValidEmail(s string) bool { return validEmail(s) }

// NormalPhone: see normalPhone.
func NormalPhone(s string) (string, bool) { return normalPhone(s) }

// plainText is min..max characters of valid UTF-8 with no control
// characters (newlines only when multiline) and no text-direction controls
// (such as U+202E, which would make text read backwards on screen).
func plainText(s string, minLen, maxLen int, multiline bool) bool {
	n := utf8.RuneCountInString(s)
	if n < minLen || n > maxLen || !utf8.ValidString(s) {
		return false
	}
	return !strings.ContainsFunc(s, func(r rune) bool {
		return (unicode.IsControl(r) && (!multiline || r != '\n')) || unicode.Is(unicode.Bidi_Control, r)
	})
}

// validEmail accepts a bare address (no display name) of sane length.
func validEmail(s string) bool {
	if len(s) > MaxEmail || strings.Count(s, "@") != 1 {
		return false
	}
	a, err := mail.ParseAddress(s)
	return err == nil && a.Name == "" && a.Address == s
}

// normalPhone drops spaces, dashes, dots and brackets and checks that what
// is left is an optional + and 8 to 15 digits (the E.164 length).
func normalPhone(s string) (string, bool) {
	var b strings.Builder
	for i, r := range s {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' && i == 0:
			b.WriteRune(r)
		case strings.ContainsRune(" -.()", r):
		default:
			return "", false
		}
	}
	n := b.String()
	digits := len(strings.TrimPrefix(n, "+"))
	return n, digits >= 8 && digits <= 15
}

func firstRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: true} }

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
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
