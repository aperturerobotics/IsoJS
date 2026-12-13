package snapshot

// Program represents a compiled JS/TS program.
type Program struct {
	// Protos are the compiled function prototypes.
	Protos []*FuncProto
	// Consts is the constant pool.
	Consts []Value
}
