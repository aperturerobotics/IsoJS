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

// Take moves the backing byte slice out of the HostBuffer.
func (h *HostBuffer) Take() []byte {
	// Move the slice out under the lock, leaving the buffer empty.
	h.mu.Lock()
	defer h.mu.Unlock()
	out := h.Data
	h.Data = nil
	return out
}
