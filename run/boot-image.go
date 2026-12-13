package run

// BootImage is the state boot modules leave, which each run starts from.
type BootImage struct {
	// Digest identifies the boot setup, and is folded into the hosts id a snapshot
	// is checked against.
	Digest string
	// Atoms is the atom table the boot modules filled.
	Atoms *Strings
	// Protos are the function prototypes the boot modules compiled.
	Protos []*FuncProto
	// GlobalNames names the globals the boot modules defined, in slot order.
	GlobalNames []Atom
	// Globals holds the values of those globals, in the same order.
	Globals []Value
}
