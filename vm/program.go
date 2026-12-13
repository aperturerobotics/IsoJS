package vm

// Program holds a compiled bytecode module ready to load into a Vm.
type Program struct {
	// Consts is the constant pool.
	Consts []Value
	// BigInts is the BigInt constants to intern when the program loads.
	BigInts []BigIntConst
	// Templates is the tagged template sites.
	Templates []TemplateSite
	// Protos is the function prototypes.
	Protos []*FuncProto
	// Globals is the global names, which give the global slot order.
	Globals []Atom
}
