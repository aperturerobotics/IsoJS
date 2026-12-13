package wgpu

// ColorOperations selects the load and store behavior of a color attachment.
type ColorOperations struct {
	Clear      bool
	ClearValue Color
	Store      StoreOp
}
