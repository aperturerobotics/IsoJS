package modules

// LoadedModule is what a loader found for one import.
type LoadedModule struct {
	// Kind is the form the loader answered with.
	Kind LoadedModuleKind
	// ID is the module's identity: equal ids are one module, and the id is the referrer of its own imports.
	ID string

	// Code is the source text of a LoadedSource.
	Code string
	// TypeScript is whether a LoadedSource is TypeScript.
	TypeScript bool

	// Module is the compiled module of a LoadedCompiled.
	Module CompiledModule
	// HasTLA is whether a LoadedCompiled module has top-level await.
	HasTLA bool

	// Value is a LoadedValue's value.
	Value HostValue
}
