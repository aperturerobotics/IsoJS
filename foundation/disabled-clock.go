package foundation

import (
	"errors"
)

// DisabledClock refuses every read of the current time while keeping UTC for
// time zone queries so deterministic date operations continue to work.
type DisabledClock struct {
	message string
}

// NewDisabledClock constructs a DisabledClock whose NowMs calls fail with message.
func NewDisabledClock(message string) DisabledClock {
	return DisabledClock{message: message}
}

// NowMs always fails with the configured error message.
func (c DisabledClock) NowMs() (float64, error) {
	return 0, errors.New(c.message)
}
