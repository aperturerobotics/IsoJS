package gpu

// GpuError describes why one or more canvases were stopped.
type GpuError struct {
	Kind     ErrorKind
	Message  string
	Canvases Stops
}

// Error implements the error interface.
func (e *GpuError) Error() string {
	return e.Message
}
