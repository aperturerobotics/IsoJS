package gpu

import (
	"github.com/aperturerobotics/isojs/core"
)

const (
	// DefaultCanvasFormat is the fallback texture format when no device is ready.
	DefaultCanvasFormat = "rgba8unorm"
	// MaxCanvasDimension is the maximum clamped canvas width or height.
	MaxCanvasDimension uint32 = 8192
)

// Arg is a single decoded GPU command argument in a batch.
type Arg struct {
	Tag   string
	Value any
}

// LossListener receives asynchronous device loss, replacement, and hang-poll ticks.
type LossListener interface {
	Lost(reason, message string)
	Replaced()
	Tick()
}

// DeviceManager abstracts the process-wide GPU device lifecycle for LiveGpu.
type DeviceManager interface {
	Prepare()
	Subscribe(listener LossListener)
	Ready() (dev *Dev, errMsg string, isReady bool)
	Get() (*Dev, error)
	Current() *Dev
	Format() (string, error)
	WatchSubmit(dev *Dev) *Watch
	Poll(dev *Dev, wait bool)
	Settle(dev *Dev, watch *Watch, interrupted func() bool)
}

// GpuEngine is the per-run GPU command replayer.
type GpuEngine interface {
	PreferredFormat() string
	LastHandle() uint64
	SavedStops() SavedStops
	Restored(last uint64)
	RestoreStops(stops SavedStops)
	Reset(dev *Dev) *GpuError
	Apply(ops []Arg, bytes []byte) *GpuError
	ShapeError(ops []Arg, message string) *GpuError
	EndFrame()
	Remove(key string)
	Resize(key string, width, height uint32)
	Error(key string) *GpuError
	Canvas(key string) *CanvasTexture
	Lost()
	Poll() *GpuError
}

// LiveContext connects LiveGpu back to the owning live run and host handler.
type LiveContext interface {
	Deliver(message core.HostValue)
	Wake()
	Interrupted() bool
	PostLocation() *core.Location
	OnGpuCanvas(key *string, state GpuCanvasState)
}

type attachedSurface struct {
	surface *GpuSurface
	width   uint32
	height  uint32
}

type surfaceFailure struct {
	key string
	why string
}

type pixelBuffer struct {
	width  uint32
	height uint32
	data   []byte
}

// ClampSize clamps canvas dimensions to [1, MaxCanvasDimension].
func ClampSize(width, height uint32) (uint32, uint32) {
	if width < 1 {
		width = 1
	}
	if width > MaxCanvasDimension {
		width = MaxCanvasDimension
	}
	if height < 1 {
		height = 1
	}
	if height > MaxCanvasDimension {
		height = MaxCanvasDimension
	}
	return width, height
}
