package gpu

import (
	"runtime"
	"sync"
)

// nativeKind says which platform handle a GpuSurface wraps.
type nativeKind uint8

const (
	nativeLayer nativeKind = iota
	nativeWindow
)

// GpuSurface holds a native platform surface handle (a CAMetalLayer on Apple
// platforms or an ANativeWindow on Android) until Close is called.
type GpuSurface struct {
	mu       sync.Mutex
	kind     nativeKind
	ptr      uintptr
	closed   bool
	onClosed func(uintptr)
}

// MetalLayer wraps a CAMetalLayer pointer on Apple platforms.
// Returns a client GpuFailure if pointer is 0 or on non-Apple platforms.
func MetalLayer(pointer uint64) (*GpuSurface, error) {
	return metalLayerForOS(pointer, runtime.GOOS, nil)
}

func metalLayerForOS(pointer uint64, goos string, release func(uintptr)) (*GpuSurface, error) {
	if pointer == 0 {
		return nil, ClientFailure("no CAMetalLayer")
	}
	if goos != "darwin" && goos != "ios" {
		return nil, ClientFailure("a CAMetalLayer exists only on Apple platforms")
	}
	return &GpuSurface{
		kind:     nativeLayer,
		ptr:      uintptr(pointer),
		onClosed: release,
	}, nil
}

// AndroidWindow wraps an ANativeWindow pointer on Android.
// Returns a client GpuFailure if pointer is 0 or on non-Android platforms.
func AndroidWindow(pointer uint64) (*GpuSurface, error) {
	return androidWindowForOS(pointer, runtime.GOOS, nil)
}

func androidWindowForOS(pointer uint64, goos string, release func(uintptr)) (*GpuSurface, error) {
	if pointer == 0 {
		return nil, ClientFailure("no ANativeWindow")
	}
	if goos != "android" {
		return nil, ClientFailure("an ANativeWindow exists only on Android")
	}
	return &GpuSurface{
		kind:     nativeWindow,
		ptr:      uintptr(pointer),
		onClosed: release,
	}, nil
}

// Layer returns the CAMetalLayer pointer if this surface is a Metal layer.
func (s *GpuSurface) Layer() (uintptr, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.kind != nativeLayer {
		return 0, false
	}
	return s.ptr, true
}

// Window returns the ANativeWindow pointer if this surface is an Android window.
func (s *GpuSurface) Window() (uintptr, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.kind != nativeWindow {
		return 0, false
	}
	return s.ptr, true
}

// Close releases the underlying native surface reference once.
func (s *GpuSurface) Close() {
	// Mark the surface closed once, taking the pointer to release.
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	ptr := s.ptr
	fn := s.onClosed
	s.ptr = 0
	s.mu.Unlock()
	if fn != nil {
		fn(ptr)
	}
}
