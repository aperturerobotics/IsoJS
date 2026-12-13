package host

// Program is a compiled script or module.
type Program struct {
	Protos  []*FuncProto
	Consts  []Value
	BigInts []BigIntConst
	// Globals holds the global names GetGlobal reads, by slot.
	Globals []Atom
	// Templates holds the strings of each tagged template site.
	Templates []TemplateSite
	// NamesConstructor records whether the code names "constructor", through
	// which it may reach a built-in constructor without its global.
	NamesConstructor bool
}
