package snapshot

// ModuleSource records the source text of a loaded module.
type ModuleSource struct {
	Name       string
	Code       string
	TypeScript bool
	LineOffset uint32
}
