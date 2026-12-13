package program

import (
	"time"
)

// PendingBlock represents a cooperative synchronous host operation waiting to resolve.
type PendingBlock struct {
	// WallSince is when the program began waiting.
	WallSince time.Time
	// Poll reports whether the wait is over and returns its result or error.
	Poll func() (ready bool, result any, err error)
	// HasResult reports whether the wait has produced a result.
	HasResult bool
	// Result is the result of the wait.
	Result any
	// Err is the error of the wait.
	Err error
}
