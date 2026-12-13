package core

// CompiledModule is an immutable compiled boot or library module.
type CompiledModule struct {
	Name   string
	Source string
	Engine Engine
}
