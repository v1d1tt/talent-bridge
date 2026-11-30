package moderation

// SetAfterCount sets a function that runs between counting a reporter's
// reports and inserting the new one, so a test can widen the race window.
func (s *Service) SetAfterCount(f func()) { s.afterCount = f }
