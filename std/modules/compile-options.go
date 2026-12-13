package modules

// CompileOptions configures a single compilation.
type CompileOptions struct {
	// TypeScript is whether the source is TypeScript.
	TypeScript bool
	// LineOffset is the number of lines added before the source, which are
	// subtracted when a position is reported.
	LineOffset uint32
}
