package mobilegpu

import (
	"github.com/aperturerobotics/isojs/mobilegpu/wgpu"
)

// Dev represents a shared GPU device generation used by a run's canvases.
type Dev struct {
	// Generation is the device generation, which changes when the device is
	// replaced.
	Generation uint64
	// Format is the device's preferred surface format.
	Format wgpu.TextureFormat
	// MaxTextureDimension2D is the largest side of a 2D texture the device
	// supports.
	MaxTextureDimension2D uint32
	// Device is the device.
	Device wgpu.Device
	// Queue is the device's queue.
	Queue wgpu.Queue
	// Factory creates the swapchain backends for native surfaces.
	Factory SurfaceFactory
	// PollAlive reports whether the device is still alive; it is nil when not
	// checked.
	PollAlive func(wait bool) bool
	// OnSubmitLock takes a lock around queue submission and returns the function
	// that releases it; it is nil when none is needed.
	OnSubmitLock func() func()
}
