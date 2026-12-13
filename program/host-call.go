package program

import (
	"sync/atomic"
)

// HostCall represents an in-flight asynchronous or durable host call.
type HostCall struct {
	// ID identifies the call.
	ID uint64
	// Path is the host function path.
	Path string
	// Detached reports whether the program no longer waits for the call.
	Detached atomic.Bool
}
