package host

// ModuleSource is the source of a named module, kept for diagnostics.
type ModuleSource struct {
	// Name is the module specifier.
	Name string
	// Code is the module source text.
	Code string
	// TypeScript reports whether Code is TypeScript.
	TypeScript bool
	// LineOffset counts wrapper lines before the body, subtracted when
	// reporting a position.
	LineOffset uint32
}
