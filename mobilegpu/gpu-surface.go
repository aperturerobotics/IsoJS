package mobilegpu

import (
	"sync/atomic"
)

// GpuSurface owns a retained native presentation surface (CAMetalLayer on Apple
// platforms or ANativeWindow on Android) until Close is called.
type GpuSurface struct {
	kind    nativeKind
	ptr     atomic.Uintptr
	release func(uintptr)
}

// Layer returns the underlying CAMetalLayer pointer, if this is a Metal surface.
func (s *GpuSurface) Layer() (uintptr, bool) {
	if s == nil || s.kind != nativeMetalLayer {
		return 0, false
	}
	ptr := s.ptr.Load()
	return ptr, ptr != 0
}

// Window returns the underlying ANativeWindow pointer, if this is an Android surface.
func (s *GpuSurface) Window() (uintptr, bool) {
	if s == nil || s.kind != nativeAndroidWindow {
		return 0, false
	}
	ptr := s.ptr.Load()
	return ptr, ptr != 0
}

// Close releases the retained native handle. Calling Close multiple times is safe.
func (s *GpuSurface) Close() {
	if s == nil {
		return
	}
	ptr := s.ptr.Swap(0)
	if ptr != 0 && s.release != nil {
		s.release(ptr)
	}
}
