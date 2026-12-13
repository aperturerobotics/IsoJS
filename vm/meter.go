package vm

// Meter tracks fuel, handover fuel, and step counts for a VM run.
type Meter struct {
	// Fuel is the steps left before the next clock and checkpoint check.
	Fuel int32
	// Handover is the steps left before the next handover to the host.
	Handover int32
	// Steps is the number of steps run, counted only when a step cap is set.
	Steps uint64
	// Counted is a flag the VM itself neither sets nor reads.
	Counted bool
	// Bytecode is a flag the VM itself neither sets nor reads.
	Bytecode bool
}
