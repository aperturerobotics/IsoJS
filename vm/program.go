package vm

// Program holds a compiled bytecode module ready to load into a Vm.
type Program struct {
	Consts    []Value
	BigInts   []BigIntConst
	Templates []TemplateSite
	Protos    []*FuncProto
	Globals   []Atom
}
