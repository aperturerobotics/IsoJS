package sessions

// NativeData represents a native or host-backed JS function object.
type NativeData struct {
	// Name is the atom of the function's name.
	Name Atom
	// FnIndex is the position of the function in the host function table.
	FnIndex int
	// Direct is the function to call instead of the table entry, or nil when the
	// table is used.
	Direct func(vm *VM, this Value, args []Value) (Value, *Value)
}
