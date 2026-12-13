package gpu

// GpuError is an error returned by the GPU replay engine.
type GpuError struct {
	// Kind says whose error it is.
	Kind GpuErrorKind
	// Message is the error's message.
	Message string
	// Canvases is the canvases the error halted.
	Canvases Stops
}

// Error implements error.
func (e *GpuError) Error() string { return e.Message }
