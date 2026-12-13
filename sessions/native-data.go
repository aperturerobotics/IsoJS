package sessions

// NativeData represents a native or host-backed JS function object.
type NativeData struct {
	Name    Atom
	FnIndex int
	Direct  func(vm *VM, this Value, args []Value) (Value, *Value)
}
