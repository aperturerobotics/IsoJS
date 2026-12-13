package modules

// LoadedModule is what a loader found for one import.
type LoadedModule struct {
	Kind LoadedModuleKind
	// ID is the module's identity: equal ids are one module, and the id is the referrer of its own imports.
	ID string

	// Code and TypeScript describe a LoadedSource.
	Code       string
	TypeScript bool

	// Module and HasTLA describe a LoadedCompiled.
	Module CompiledModule
	HasTLA bool

	// Value is a LoadedValue's value.
	Value HostValue
}
