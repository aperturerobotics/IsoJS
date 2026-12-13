package modules

// LoweredModule is the output of lowering an ES module or entry program.
type LoweredModule struct {
	Code          string
	PrologueLines uint32
	StaticImports []string
}
