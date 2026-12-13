package core

// CompileOptions configures module compilation.
type CompileOptions struct {
	// TypeScript reports whether the source is TypeScript.
	TypeScript bool
	// LineOffset is the number of lines the source is shifted down by in positions
	// and diagnostics.
	LineOffset uint32
}
