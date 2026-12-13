package core

// CompiledModule is an immutable compiled boot or library module.
type CompiledModule struct {
	// Name is the module name.
	Name string
	// Source is the module source text.
	Source string
	// Engine is the engine that compiled the module.
	Engine Engine
}
