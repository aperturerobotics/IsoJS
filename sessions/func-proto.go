package sessions

// FuncProto describes a compiled function or module entry.
type FuncProto struct {
	Name  Atom
	Entry func(vm *VM, this Value, args []Value) (Value, *Value)
}
