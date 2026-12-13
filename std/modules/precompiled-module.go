package modules

import (
	_ "embed"
)

// PrecompiledModule is a module compiled ahead of time, with the source facts a loader needs.
type PrecompiledModule struct {
	// ID is the module's canonical name.
	ID string
	// Bytes is the compiled module as .psbc bytes, for a cache.
	Bytes []byte
	// Module is the compiled module.
	Module CompiledModule
	// HasTLA is whether the module has top-level await.
	HasTLA bool
	// StaticImports are the specifiers of its static imports, for a loader that must find them ahead of time.
	StaticImports []string
	// TypeScript is whether the module is TypeScript.
	TypeScript bool
}
