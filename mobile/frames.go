package mobile

import (
	"github.com/aperturerobotics/isojs/core"
)

// Pointer describes the active pointer coordinates and press state for a frame.
type Pointer struct {
	// X is the pointer's horizontal position.
	X float64
	// Y is the pointer's vertical position.
	Y float64
	// Down reports whether the pointer is pressed.
	Down bool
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

// AdoptLiveFrames binds a LiveFrames sender to run.
func AdoptLiveFrames(run *LiveRun) *LiveFrames {
	lf := &LiveFrames{}
	lf.run.Store(run)
	return lf
}
