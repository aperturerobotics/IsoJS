package sessions

// CompiledModule holds a compiled module ready to be merged into a VM.
type CompiledModule struct {
	Name   string
	Source string
	Hash   uint64
	Entry  func(vm *VM) (Value, *Value)
}
