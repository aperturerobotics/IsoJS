package replay

// CheckOp is the decoded summary of a batch op that Checks needs for resource
// accounting and handle liveness validation.
type CheckOp struct {
	Op      string
	Key     string
	Handle  uint32
	Size    uint64
	Targets []string // canvas keys rendered into by the op
}
