// Package mobilegpu manages native mobile GPU surfaces (CAMetalLayer on Apple,
// ANativeWindow on Android) and asynchronous canvas presentation into them.
package mobilegpu

// GpuErrorKind classifies mobile GPU errors.
type GpuErrorKind uint8

const (
	// GpuErrorClient is a failure caused by the caller's arguments.
	GpuErrorClient GpuErrorKind = iota
	// GpuErrorDevice is a failure of the GPU device.
	GpuErrorDevice
	// GpuErrorSurface is a failure of the presentation surface.
	GpuErrorSurface
)

// GpuFailure is an error returned by mobile GPU surface and device operations.
type GpuFailure struct {
	// Kind is the category of the failure.
	Kind GpuErrorKind
	// Message is the failure message.
	Message string
}

// Error returns the failure message.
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

// MetalLayer wraps a CAMetalLayer pointer, retaining it until Close is called.
// Fails with a client GpuFailure on zero pointers or non-Apple platforms.
func MetalLayer(pointer uint64) (*GpuSurface, *GpuFailure) {
	// Reject a missing layer and a non-Apple platform.
	if pointer == 0 {
		return nil, ClientFailure("no CAMetalLayer")
	}
	if !isApplePlatform {
		return nil, ClientFailure("a CAMetalLayer exists only on Apple platforms")
	}

	// Read the retain and release hooks under the lock, then retain the layer.
	ptr := uintptr(pointer)
	metalHooksMu.RLock()
	retain := retainMetalLayer
	release := releaseMetalLayer
	metalHooksMu.RUnlock()
	if retain != nil {
		retain(ptr)
	}

	// Wrap the retained layer.
	s := &GpuSurface{
		kind:    nativeMetalLayer,
		release: release,
	}
	s.ptr.Store(ptr)
	return s, nil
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
	s := &GpuSurface{
		kind:    nativeAndroidWindow,
		release: releaseAndroidWindow,
	}
	s.ptr.Store(ptr)
	return s, nil
}
