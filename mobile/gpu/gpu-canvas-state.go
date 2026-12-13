package gpu

// GpuCanvasState is what a GPU canvas shows, as told to the host.
//
// Opaque applies to CanvasLive; Reason to CanvasUnavailable and CanvasLost; Kind, Message,
// Report, Line, and Column to CanvasStopped. With Report, a program error is reported once;
// a client error is logged.
type GpuCanvasState struct {
	// State is what the canvas shows.
	State GpuCanvasStateKind
	// Opaque says the live canvas has no transparency.
	Opaque bool
	// Reason says why the canvas is unavailable or lost.
	Reason string
	// Kind says whose error stopped the canvas.
	Kind GpuErrorKind
	// Message is the error's message.
	Message string
	// Report says the error is reported once; false means it is logged.
	Report bool
	// Line is the line in the program where the error arose, if known.
	Line *uint32
	// Column is the column in the program where the error arose, if known.
	Column *uint32
}
