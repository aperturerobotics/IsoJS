package gpu

import (
	"runtime"
	"sync/atomic"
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
	kind     nativeKind
	ptr      atomic.Uintptr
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
	s := &GpuSurface{
		kind:     nativeLayer,
		onClosed: release,
	}
	s.ptr.Store(uintptr(pointer))
	return s, nil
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
	s := &GpuSurface{
		kind:     nativeWindow,
		onClosed: release,
	}
	s.ptr.Store(uintptr(pointer))
	return s, nil
}

// Layer returns the CAMetalLayer pointer if this surface is a Metal layer.
func (s *GpuSurface) Layer() (uintptr, bool) {
	if s.kind != nativeLayer {
		return 0, false
	}
	ptr := s.ptr.Load()
	return ptr, ptr != 0
}

// Window returns the ANativeWindow pointer if this surface is an Android window.
func (s *GpuSurface) Window() (uintptr, bool) {
	if s.kind != nativeWindow {
		return 0, false
	}
	ptr := s.ptr.Load()
	return ptr, ptr != 0
}

// Close releases the underlying native surface reference once.
func (s *GpuSurface) Close() {
	ptr := s.ptr.Swap(0)
	if ptr == 0 {
		return
	}
	if s.onClosed != nil {
		s.onClosed(ptr)
	}
}
