package modules

// ModuleAnalysis holds the static analysis result of a JS/TS module.
type ModuleAnalysis struct {
	LocalHasTLA   bool
	StaticImports []StaticImport
}
