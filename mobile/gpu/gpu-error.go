package gpu

// GpuError is an error returned by the GPU replay engine.
type GpuError struct {
	Kind     GpuErrorKind
	Message  string
	Canvases Stops
}

// Error implements error.
func (e *GpuError) Error() string { return e.Message }
