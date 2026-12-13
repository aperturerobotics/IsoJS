package sessions

// FuncProto describes a compiled function or module entry.
type FuncProto struct {
	// Name is the atom of the function's name.
	Name Atom
	// Entry runs the function with a receiver and arguments, and returns its
	// result or the value it threw.
	Entry func(vm *VM, this Value, args []Value) (Value, *Value)
}
