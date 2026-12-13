package run

// ProtoMeta holds per-function metadata the interpreter consults (source positions).
type ProtoMeta struct {
	// Offsets are source offsets, indexed by instruction.
	Offsets []uint32
}
