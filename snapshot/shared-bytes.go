package snapshot

import (
	"sync"
	"unsafe"
)

// SharedBytes wraps a mutex-guarded byte slice that may be shared across TypedArrays and VMs.
type SharedBytes struct {
	mu sync.Mutex
	// Data is the shared content; hold the lock to access it.
	Data []byte
}

// NewSharedBytes allocates a SharedBytes buffer.
func NewSharedBytes(data []byte) *SharedBytes {
	cp := make([]byte, len(data))
	copy(cp, data)
	return &SharedBytes{Data: cp}
}

// Addr returns a stable pointer identity for deduplication across VMs.
func (sb *SharedBytes) Addr() uintptr {
	return uintptr(unsafe.Pointer(sb))
}

// TryCapacity returns the backing slice capacity without blocking if contended.
func (sb *SharedBytes) TryCapacity() uint64 {
	if sb == nil || !sb.mu.TryLock() {
		return 0
	}
	defer sb.mu.Unlock()
	return uint64(cap(sb.Data))
}

// CopyBytes returns a copy of the underlying bytes.
func (sb *SharedBytes) CopyBytes() []byte {
	// Acquire lock and return an independent copy of the shared buffer.
	if sb == nil {
		return nil
	}
	sb.mu.Lock()
	defer sb.mu.Unlock()
	out := make([]byte, len(sb.Data))
	copy(out, sb.Data)
	return out
}
