package gpu

// Stops indicates which canvases a GpuError halted.
type Stops struct {
	// All says the error halted every canvas of the run.
	All bool
	// Canvases is the keys of the halted canvases when All is false.
	Canvases []string
}
