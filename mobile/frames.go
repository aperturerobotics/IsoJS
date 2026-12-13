package mobile

import (
	"sync"

	"github.com/aperturerobotics/isojs/core"
)

// Pointer describes the active pointer coordinates and press state for a frame.
type Pointer struct {
	X    float64
	Y    float64
	Down bool
}

// CloseRect describes the bounding rectangle of the close button area.
type CloseRect struct {
	X      float64
	Y      float64
	Width  float64
	Height float64
}

// Frame holds the per-frame metrics delivered to a live widget without JSON serialization.
type Frame struct {
	T          float64
	DT         float64
	Width      float64
	Height     float64
	Scale      float64
	Pointer    *Pointer
	Dark       bool
	Fullscreen bool
	Close      *CloseRect
}

// FrameMessage constructs the HostValue equivalent to the app's JSON frame message,
// preserving exact field order for parity with ParseJSON.
func FrameMessage(f Frame) core.HostValue {
	// Build optional pointer object or null.
	pointer := core.NullValue()
	if f.Pointer != nil {
		pointer = core.ObjectValue(
			core.ObjectField{Key: "x", Value: core.NumberValue(f.Pointer.X)},
			core.ObjectField{Key: "y", Value: core.NumberValue(f.Pointer.Y)},
			core.ObjectField{Key: "down", Value: core.BoolValue(f.Pointer.Down)},
		)
	}

	// Build optional close-button rectangle or null.
	closeRect := core.NullValue()
	if f.Close != nil {
		closeRect = core.ObjectValue(
			core.ObjectField{Key: "x", Value: core.NumberValue(f.Close.X)},
			core.ObjectField{Key: "y", Value: core.NumberValue(f.Close.Y)},
			core.ObjectField{Key: "width", Value: core.NumberValue(f.Close.Width)},
			core.ObjectField{Key: "height", Value: core.NumberValue(f.Close.Height)},
		)
	}

	// Assemble the outer envelope and inner frame payload in canonical order.
	return core.ObjectValue(
		core.ObjectField{Key: "type", Value: core.StringValue("frame")},
		core.ObjectField{
			Key: "frame",
			Value: core.ObjectValue(
				core.ObjectField{Key: "t", Value: core.NumberValue(f.T)},
				core.ObjectField{Key: "dt", Value: core.NumberValue(f.DT)},
				core.ObjectField{Key: "width", Value: core.NumberValue(f.Width)},
				core.ObjectField{Key: "height", Value: core.NumberValue(f.Height)},
				core.ObjectField{Key: "scale", Value: core.NumberValue(f.Scale)},
				core.ObjectField{Key: "pointer", Value: pointer},
				core.ObjectField{Key: "dark", Value: core.BoolValue(f.Dark)},
				core.ObjectField{Key: "fullscreen", Value: core.BoolValue(f.Fullscreen)},
				core.ObjectField{Key: "close", Value: closeRect},
			),
		},
	)
}

// LiveFrames holds a direct reference to a LiveRun for low-overhead frame delivery.
type LiveFrames struct {
	mu  sync.Mutex
	run *LiveRun
}

// AdoptLiveFrames binds a LiveFrames sender to run.
func AdoptLiveFrames(run *LiveRun) *LiveFrames {
	return &LiveFrames{run: run}
}

// Send delivers a Frame directly to the underlying run without JSON encoding.
// Returns 0 on success, or 1 if the run has ended or been closed.
func (lf *LiveFrames) Send(f Frame) int32 {
	// Snapshot the run reference under lock.
	lf.mu.Lock()
	run := lf.run
	lf.mu.Unlock()
	if run == nil {
		return 1
	}

	// Enqueue the structured frame message on the run.
	if err := run.DeliverValue(FrameMessage(f)); err != nil {
		return 1
	}
	return 0
}

// Close releases the reference to the underlying LiveRun.
func (lf *LiveFrames) Close() {
	lf.mu.Lock()
	lf.run = nil
	lf.mu.Unlock()
}
