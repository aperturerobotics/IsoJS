package rt

import (
	"sync"
)

// HostBuffer is a mutex-guarded byte buffer shared across host boundaries.
type HostBuffer struct {
	mu sync.Mutex
	// Data holds the bytes.
	Data []byte
}
