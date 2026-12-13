package program

// RuntimeSetup holds configuration shared by all programs created on a Runtime.
type RuntimeSetup struct {
	Offload           bool
	CompileStackBytes int
}
