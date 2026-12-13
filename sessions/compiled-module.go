package sessions

// CompiledModule holds a compiled module ready to be merged into a VM.
type CompiledModule struct {
	// Name is the name the module is reported under.
	Name string
	// Source is the source text the module was compiled from.
	Source string
	// Hash is the hash of the compiled bytecode.
	Hash uint64
	// Entry runs the module and returns its result or the value it threw.
	Entry func(vm *VM) (Value, *Value)
}
