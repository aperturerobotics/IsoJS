package mobile

// Frame holds the per-frame metrics delivered to a live widget without JSON serialization.
type Frame struct {
	// T is the time of the frame.
	T float64
	// DT is the time since the previous frame.
	DT float64
	// Width is the widget width.
	Width float64
	// Height is the widget height.
	Height float64
	// Scale is the display scale factor.
	Scale float64
	// Pointer is the active pointer, or nil when there is none.
	Pointer *Pointer
	// Dark reports whether the app is in dark mode.
	Dark bool
	// Fullscreen reports whether the widget is fullscreen.
	Fullscreen bool
	// Close is the close button area, or nil when there is none.
	Close *CloseRect
}
