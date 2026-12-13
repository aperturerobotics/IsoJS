package gpu

// GpuError describes why one or more canvases were stopped.
type GpuError struct {
	// Kind says whose error it is.
	Kind ErrorKind
	// Message is the error's message.
	Message string
	// Canvases is the canvases the error halted.
	Canvases Stops
}

// Error implements the error interface.
func (e *GpuError) Error() string {
	return e.Message
}
