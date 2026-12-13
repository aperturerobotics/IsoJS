package snapshot

// Program represents a compiled JS/TS program.
type Program struct {
	Protos []*FuncProto
	Consts []Value
}
