package mobilegpu

import (
	"sync"
)

// GpuSurface owns a retained native presentation surface (CAMetalLayer on Apple
// platforms or ANativeWindow on Android) until Close is called.
type GpuSurface struct {
	mu      sync.Mutex
	kind    nativeKind
	ptr     uintptr
	release func(uintptr)
}

// Layer returns the underlying CAMetalLayer pointer, if this is a Metal surface.
func (s *GpuSurface) Layer() (uintptr, bool) {
	if s == nil {
		return 0, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.kind == nativeMetalLayer && s.ptr != 0 {
		return s.ptr, true
	}
	return 0, false
}

// Window returns the underlying ANativeWindow pointer, if this is an Android surface.
func (s *GpuSurface) Window() (uintptr, bool) {
	if s == nil {
		return 0, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.kind == nativeAndroidWindow && s.ptr != 0 {
		return s.ptr, true
	}
	return 0, false
}

// Close releases the retained native handle. Calling Close multiple times is safe.
func (s *GpuSurface) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	ptr := s.ptr
	release := s.release
	s.ptr = 0
	s.kind = nativeNone
	s.release = nil
	s.mu.Unlock()
	if ptr != 0 && release != nil {
		release(ptr)
	}
}
