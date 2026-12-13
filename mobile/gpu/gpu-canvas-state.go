package gpu

// GpuCanvasState is what a GPU canvas shows, as told to the host.
//
// Opaque applies to CanvasLive; Reason to CanvasUnavailable and CanvasLost; Kind, Message,
// Report, Line, and Column to CanvasStopped. With Report, a program error is reported once;
// a client error is logged.
type GpuCanvasState struct {
	State   GpuCanvasStateKind
	Opaque  bool
	Reason  string
	Kind    GpuErrorKind
	Message string
	Report  bool
	Line    *uint32
	Column  *uint32
}
