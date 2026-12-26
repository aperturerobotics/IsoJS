package host

import (
	"sync/atomic"
)

// test262DoneOK is a sentinel stored in Test262State.done when $DONE is called
// with a nil error, distinguishing a clean completion from an uncalled state.
var test262DoneOK string

// Test262State records the first $DONE call of a run. It is safe for
// concurrent use.
type Test262State struct {
	done atomic.Pointer[string]
}

// Done records a $DONE call; only the first counts.
func (s *Test262State) Done(err *string) {
	if err == nil {
		err = &test262DoneOK
	}
	s.done.CompareAndSwap(nil, err)
}

// Result returns whether $DONE was called, and with what error.
func (s *Test262State) Result() (bool, *string) {
	p := s.done.Load()
	if p == nil {
		return false, nil
	}
	if p == &test262DoneOK {
		return true, nil
	}
	return true, p
}
