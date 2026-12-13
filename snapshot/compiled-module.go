package snapshot

// CompiledModule represents a precompiled JS/TS module for boot extensions.
type CompiledModule struct {
	// Name is the module specifier.
	Name string
	// Code is the module source text.
	Code string
	// TypeScript reports whether Code is TypeScript.
	TypeScript bool
	// Program is the compiled module program.
	Program *Program
	// Execute optionally provides custom synchronous execution behavior when running in a VM.
	Execute func(vm *VM) (Value, error)
}
