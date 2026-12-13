package gpu

// Stops indicates which canvases a GpuError halted.
type Stops struct {
	All      bool
	Canvases []string
}
