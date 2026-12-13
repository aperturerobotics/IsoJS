package modules

// ResolvedEdge is what an import specifier resolved to.
type ResolvedEdge struct {
	// Kind is what the specifier resolved to.
	Kind EdgeKind
	// ID names the compiled module or value of an EdgeCompiled or EdgeValue.
	ID string
	// HasTLA is whether an EdgeCompiled's module has top-level await, directly or through an import.
	HasTLA bool
}
