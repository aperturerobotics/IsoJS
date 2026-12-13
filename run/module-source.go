package run

// ModuleSource names a module's source for stack traces.
type ModuleSource struct {
	Name       string
	Code       string
	TypeScript bool
	LineOffset uint32
}
