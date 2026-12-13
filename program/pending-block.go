package program

import (
	"time"
)

// PendingBlock represents a cooperative synchronous host operation waiting to resolve.
type PendingBlock struct {
	WallSince time.Time
	Poll      func() (ready bool, result any, err error)
	HasResult bool
	Result    any
	Err       error
}
