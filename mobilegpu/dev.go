package mobilegpu

import (
	"github.com/aperturerobotics/isojs/mobilegpu/wgpu"
)

// Dev represents a shared GPU device generation used by a run's canvases.
type Dev struct {
	Generation            uint64
	Format                wgpu.TextureFormat
	MaxTextureDimension2D uint32
	Device                wgpu.Device
	Queue                 wgpu.Queue
	Factory               SurfaceFactory
	PollAlive             func(wait bool) bool
	OnSubmitLock          func() func()
}
