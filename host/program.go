package host

// Program is a compiled script or module.
type Program struct {
	// Protos are the compiled function prototypes; Protos[0] is the program body.
	Protos []*FuncProto
	// Consts is the constant pool.
	Consts []Value
	// BigInts are the BigInt constants.
	BigInts []BigIntConst
	// Globals holds the global names GetGlobal reads, by slot.
	Globals []Atom
	// Templates holds the strings of each tagged template site.
	Templates []TemplateSite
	// NamesConstructor records whether the code names "constructor", through
	// which it may reach a built-in constructor without its global.
	NamesConstructor bool
}
