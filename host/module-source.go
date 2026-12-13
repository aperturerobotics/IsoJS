package host

// ModuleSource is the source of a named module, kept for diagnostics.
type ModuleSource struct {
	Name       string
	Code       string
	TypeScript bool
	// LineOffset counts wrapper lines before the body, subtracted when
	// reporting a position.
	LineOffset uint32
}
