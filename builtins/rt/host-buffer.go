package rt

import (
	"sync"
)

// HostBuffer is a mutex-guarded byte buffer shared across host boundaries.
type HostBuffer struct {
	mu   sync.Mutex
	Data []byte
}

// Take moves the backing byte slice out of the HostBuffer.
func (h *HostBuffer) Take() []byte {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := h.Data
	h.Data = nil
	return out
}
