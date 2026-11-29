package profile

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/v1d1tt/talent-bridge/internal/store"
)

// CoachView is an athlete's profile as a coach sees it: the public card
// (GLOSSARY "Profile"). It is the only type a coach-facing response may use
// for a profile (the athlete's preview now, the scouting list in slice 10).
//
// Privacy by design: the type has no field for contact details, the
// athlete's email or the guardian's email, and it is built only from
// store.CoachProfileRow, whose query does not select them. So no code path
// can put them in a coach-facing response by mistake; coach_test.go fails
// when a field is added.
type CoachView struct {
	AthleteID   string          `json:"athlete_id"`
	DisplayName string          `json:"display_name"`
	AgeBand     *Option         `json:"age_band"`   // null until the athlete picks one
	Region      *Option         `json:"region"`     // null until the athlete picks one
	Handedness  *string         `json:"handedness"` // right | left | null
	Bio         string          `json:"bio"`
	KeyFrames   []CoachKeyFrame `json:"key_frames"`
}

// Option is a code with its English name, for example {"16_17", "16-17"}.
type Option struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// CoachKeyFrame is one chosen key frame: a short-lived read URL only.
type CoachKeyFrame struct {
	URL string `json:"url"`
}

// ErrNoProfile means the athlete has not saved a profile yet.
var ErrNoProfile = errors.New("profile: not saved yet")

// CoachView reads an athlete's public card. Key frame URLs are signed only
// when Blob Storage is on.
func (s *Service) CoachView(ctx context.Context, athlete pgtype.UUID) (CoachView, error) {
	row, err := s.db.Queries.CoachProfile(ctx, athlete)
	if errors.Is(err, pgx.ErrNoRows) {
		return CoachView{}, ErrNoProfile
	}
	if err != nil {
		return CoachView{}, err
	}
	var paths []string
	if s.blobs != nil {
		if paths, err = s.db.Queries.CoachProfileKeyFrames(ctx, athlete); err != nil {
			return CoachView{}, err
		}
	}
	urls := make([]string, 0, len(paths))
	for _, p := range paths {
		u, err := s.blobs.ReadURL(ctx, p)
		if err != nil {
			return CoachView{}, err
		}
		urls = append(urls, u)
	}
	return newCoachView(row, urls), nil
}

// newCoachView copies the public card into the coach-facing shape.
func newCoachView(row store.CoachProfileRow, keyFrameURLs []string) CoachView {
	v := CoachView{
		AthleteID:   row.UserID.String(),
		DisplayName: row.DisplayName,
		AgeBand:     option(row.AgeBand, row.AgeBandName),
		Region:      option(row.Region, row.RegionName),
		Bio:         row.Bio,
		KeyFrames:   make([]CoachKeyFrame, 0, len(keyFrameURLs)),
	}
	if row.Handedness.Valid {
		h := string(row.Handedness.Handedness)
		v.Handedness = &h
	}
	for _, u := range keyFrameURLs {
		v.KeyFrames = append(v.KeyFrames, CoachKeyFrame{URL: u})
	}
	return v
}

func option(code, name pgtype.Text) *Option {
	if !code.Valid {
		return nil
	}
	return &Option{Code: code.String, Name: name.String}
}
