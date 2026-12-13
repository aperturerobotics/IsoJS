package vm

// Meter tracks fuel, handover fuel, and step counts for a VM run.
type Meter struct {
	Fuel     int32
	Handover int32
	Steps    uint64
	Counted  bool
	Bytecode bool
}
