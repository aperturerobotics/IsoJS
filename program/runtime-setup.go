package program

// RuntimeSetup holds configuration shared by all programs created on a Runtime.
type RuntimeSetup struct {
	// Offload enables offloading the run to a worker.
	Offload bool
	// CompileStackBytes is the stack size in bytes that compilation uses.
	CompileStackBytes int
}
