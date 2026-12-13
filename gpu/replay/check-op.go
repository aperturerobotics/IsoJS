package replay

// CheckOp is the decoded summary of a batch op that Checks needs for resource
// accounting and handle liveness validation.
type CheckOp struct {
	// Op is the op's name.
	Op string
	// Key is the canvas key a context op names.
	Key string
	// Handle is the handle the op creates, destroys or uses.
	Handle uint32
	// Size is the byte size of the resource a create op makes.
	Size uint64
	// Targets is the canvas keys the op renders into.
	Targets []string
}
