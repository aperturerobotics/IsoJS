package wgpu

// ColorOperations selects the load and store behavior of a color attachment.
type ColorOperations struct {
	// Clear selects clearing the attachment at the start of the pass instead of
	// loading its contents.
	Clear bool
	// ClearValue is the color the attachment is cleared to.
	ClearValue Color
	// Store selects whether the pass keeps or discards the drawn result.
	Store StoreOp
}
