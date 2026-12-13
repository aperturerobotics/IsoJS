package snapshot

// CompiledModule represents a precompiled JS/TS module for boot extensions.
type CompiledModule struct {
	Name       string
	Code       string
	TypeScript bool
	Program    *Program
	// Execute optionally provides custom synchronous execution behavior when running in a VM.
	Execute func(vm *VM) (Value, error)
}
