package modules

// LoweredModule is the output of lowering an ES module or entry program.
type LoweredModule struct {
	// Code is the lowered source.
	Code string
	// PrologueLines is the number of lines the lowering put before the source.
	PrologueLines uint32
	// StaticImports lists the specifiers of the module's static imports.
	StaticImports []string
}
