package runtime

// CompiledModule represents a pre-compiled synchronous named module.
type CompiledModule struct {
	// Name is the module specifier.
	Name string
	// Source is the module source text.
	Source string
	// TypeScript reports whether the source is TypeScript.
	TypeScript bool
	// LineOffset is the number of lines the source is shifted by in diagnostics.
	LineOffset uint32
}
