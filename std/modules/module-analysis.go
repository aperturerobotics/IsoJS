package modules

// ModuleAnalysis holds the static analysis result of a JS/TS module.
type ModuleAnalysis struct {
	// LocalHasTLA is whether the module itself has top-level await, not counting
	// its imports.
	LocalHasTLA bool
	// StaticImports lists the module's runtime imports.
	StaticImports []StaticImport
}
