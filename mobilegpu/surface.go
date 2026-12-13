// Package mobilegpu manages native mobile GPU surfaces (CAMetalLayer on Apple,
// ANativeWindow on Android) and asynchronous canvas presentation into them.
package mobilegpu

import (
	"sync"
)

// GpuErrorKind classifies mobile GPU errors.
type GpuErrorKind uint8

const (
	GpuErrorClient GpuErrorKind = iota
	GpuErrorDevice
	GpuErrorSurface
)

// GpuFailure is an error returned by mobile GPU surface and device operations.
type GpuFailure struct {
	Kind    GpuErrorKind
	Message string
}

func (e *GpuFailure) Error() string {
	return e.Message
}

// ClientFailure constructs a client-category GpuFailure.
func ClientFailure(msg string) *GpuFailure {
	return &GpuFailure{Kind: GpuErrorClient, Message: msg}
}

type nativeKind uint8

const (
	nativeNone nativeKind = iota
	nativeMetalLayer
	nativeAndroidWindow
)

// GpuSurface owns a retained native presentation surface (CAMetalLayer on Apple
// platforms or ANativeWindow on Android) until Close is called.
type GpuSurface struct {
	mu      sync.Mutex
	kind    nativeKind
	ptr     uintptr
	release func(uintptr)
}

// MetalLayer wraps a CAMetalLayer pointer, retaining it until Close is called.
// Fails with a client GpuFailure on zero pointers or non-Apple platforms.
func MetalLayer(pointer uint64) (*GpuSurface, *GpuFailure) {
	if pointer == 0 {
		return nil, ClientFailure("no CAMetalLayer")
	}
	if !isApplePlatform {
		return nil, ClientFailure("a CAMetalLayer exists only on Apple platforms")
	}
	ptr := uintptr(pointer)
	metalHooksMu.RLock()
	retain := retainMetalLayer
	release := releaseMetalLayer
	metalHooksMu.RUnlock()
	if retain != nil {
		retain(ptr)
	}
	return &GpuSurface{
		kind:    nativeMetalLayer,
		ptr:     ptr,
		release: release,
	}, nil
}

// AndroidWindow takes ownership of an ANativeWindow pointer (one reference),
// releasing it when Close is called. Fails on zero pointers or non-Android platforms.
func AndroidWindow(pointer uint64) (*GpuSurface, *GpuFailure) {
	if pointer == 0 {
		return nil, ClientFailure("no ANativeWindow")
	}
	if !isAndroidPlatform {
		return nil, ClientFailure("an ANativeWindow exists only on Android")
	}
	ptr := uintptr(pointer)
	return &GpuSurface{
		kind:    nativeAndroidWindow,
		ptr:     ptr,
		release: releaseAndroidWindow,
	}, nil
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
