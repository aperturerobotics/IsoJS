package host

import (
	"sync"
)

// Test262State records the first $DONE call of a run. It is safe for
// concurrent use.
type Test262State struct {
	mu        sync.Mutex
	called    bool
	doneError *string
}

// Done records a $DONE call; only the first counts.
func (s *Test262State) Done(err *string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.called {
		s.called, s.doneError = true, err
	}
}

// Result returns whether $DONE was called, and with what error.
func (s *Test262State) Result() (bool, *string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.called, s.doneError
}
