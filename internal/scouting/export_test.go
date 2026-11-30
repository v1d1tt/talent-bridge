package scouting

// SetAfterCount sets a function that runs between counting a coach's
// requests and inserting the new one, so a test can widen the race window.
func (s *Service) SetAfterCount(f func()) { s.afterCount = f }
