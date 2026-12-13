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
	// Tag is the argument's tag.
	Tag string
	// Value is the argument's decoded value.
	Value any
}

// LossListener receives asynchronous device loss, replacement, and hang-poll ticks.
type LossListener interface {
	// Lost tells that the device was lost, with the loss's reason and message.
	Lost(reason, message string)
	// Replaced tells that a replacement device is ready.
	Replaced()
	// Tick tells to poll the run's engine for hung submissions.
	Tick()
}

// DeviceManager abstracts the process-wide GPU device lifecycle for LiveGpu.
type DeviceManager interface {
	// Prepare starts making the shared device if it is not made yet.
	Prepare()
	// Subscribe registers listener for loss, replacement and tick events.
	Subscribe(listener LossListener)
	// Ready returns the device, or the reason there is none, and whether making it
	// has finished; it does not wait.
	Ready() (dev *Dev, errMsg string, isReady bool)
	// Get returns the device, waiting for it to be made.
	Get() (*Dev, error)
	// Current returns the device if it is ready, else nil; it does not wait.
	Current() *Dev
	// Format returns the canvas texture format the platform prefers.
	Format() (string, error)
	// WatchSubmit returns a Watch for the work submitted on dev so far.
	WatchSubmit(dev *Dev) *Watch
	// Poll processes the completions of dev's work; with wait it blocks until none
	// is queued.
	Poll(dev *Dev, wait bool)
	// Settle waits until watch is done, returning early when interrupted reports
	// true.
	Settle(dev *Dev, watch *Watch, interrupted func() bool)
}

// GpuEngine is the per-run GPU command replayer.
type GpuEngine interface {
	// PreferredFormat returns the canvas format the program is told to use.
	PreferredFormat() string
	// LastHandle returns the highest resource handle created so far.
	LastHandle() uint64
	// SavedStops returns the stops of canvases for a snapshot.
	SavedStops() SavedStops
	// Restored marks the handles up to last as stale after a restore from a
	// snapshot.
	Restored(last uint64)
	// RestoreStops restores the stopped canvases of a snapshot.
	RestoreStops(stops SavedStops)
	// Reset recovers from a device loss by moving the engine to dev.
	Reset(dev *Dev) *GpuError
	// Apply replays a batch of ops with its binary payload.
	Apply(ops []Arg, bytes []byte) *GpuError
	// ShapeError stops the canvases a malformed batch affects, without replaying
	// it.
	ShapeError(ops []Arg, message string) *GpuError
	// EndFrame ends the frame, so canvases count as fresh for the next one.
	EndFrame()
	// Remove forgets the canvas key.
	Remove(key string)
	// Resize sets the physical pixel size of canvas key.
	Resize(key string, width, height uint32)
	// Error returns the error that stopped canvas key, or nil.
	Error(key string) *GpuError
	// Canvas returns the newest rendered texture of canvas key, or nil if it has
	// not been drawn.
	Canvas(key string) *CanvasTexture
	// Lost records that the device was lost.
	Lost()
	// Poll checks for a device loss or hung submissions without blocking,
	// returning the error.
	Poll() *GpuError
}

// LiveContext connects LiveGpu back to the owning live run and host handler.
type LiveContext interface {
	// Deliver sends message to the guest program.
	Deliver(message core.HostValue)
	// Wake wakes the run so it handles pending GPU events.
	Wake()
	// Interrupted reports whether the run was interrupted.
	Interrupted() bool
	// PostLocation returns the program location of the post being handled.
	PostLocation() *core.Location
	// OnGpuCanvas tells the host the state of canvas key, or of every canvas when
	// key is nil.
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
	// Clamp each side separately into the range of one to the largest canvas
	// dimension.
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
