package hostfunc

// BodySurface is the functions of a response's body.
type BodySurface struct {
	// Locked is the getter of the live locked accessor.
	Locked *HostFunction
	// Cancel is body.cancel.
	Cancel *HostFunction
	// Attach is getReader's work: a new reader and the function its closed
	// asks once, or false when the stream is locked.
	Attach func() (reader HostValue, closed *HostFunction, ok bool)
	// Unsupported is tee, pipeThrough and pipeTo.
	Unsupported []HostProperty
	// Iterate is the Symbol.asyncIterator method.
	Iterate *HostFunction
}
