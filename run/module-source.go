package run

// ModuleSource names a module's source for stack traces.
type ModuleSource struct {
	// Name is the file name shown in stack traces.
	Name string
	// Code is the module's source text.
	Code string
	// TypeScript is true when the source is TypeScript.
	TypeScript bool
	// LineOffset is the number of prepended wrapper lines subtracted from reported
	// lines.
	LineOffset uint32
}
