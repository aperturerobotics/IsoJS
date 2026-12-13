package program

import (
	"sync/atomic"
)

// HostCall represents an in-flight asynchronous or durable host call.
type HostCall struct {
	ID       uint64
	Path     string
	Detached atomic.Bool
}
