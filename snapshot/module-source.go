package snapshot

// ModuleSource records the source text of a loaded module.
type ModuleSource struct {
	// Name is the module specifier.
	Name string
	// Code is the module source text.
	Code string
	// TypeScript reports whether Code is TypeScript.
	TypeScript bool
	// LineOffset is the number of lines the source is shifted by in reported positions.
	LineOffset uint32
}
