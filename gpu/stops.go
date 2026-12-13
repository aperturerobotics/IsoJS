package gpu

// Stops specifies which canvases an error stopped.
type Stops struct {
	// All says the error halted every canvas.
	All bool
	// Canvases is the keys of the halted canvases when All is false.
	Canvases []string
}
