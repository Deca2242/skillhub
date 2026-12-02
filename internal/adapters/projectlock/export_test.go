package projectlock

import "time"

// SetTiming changes the mutex waits of a store, for tests.
func (s *Store) SetTiming(acquire, stale, poll time.Duration) {
	s.acquire, s.stale, s.poll = acquire, stale, poll
}
