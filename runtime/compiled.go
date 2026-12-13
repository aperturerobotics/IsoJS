package runtime

// Compiled represents a pre-compiled program ready to execute in any Runtime.
type Compiled struct {
	// Source is the program source text.
	Source string
	// TypeScript reports whether the source is TypeScript.
	TypeScript bool
	// LineOffset is the number of lines the source is shifted by in diagnostics.
	LineOffset uint32
}
