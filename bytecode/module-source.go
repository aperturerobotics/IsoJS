package bytecode

// ModuleSource is the original module text kept alongside its bytecode so stack
// traces, Function.prototype.toString, and snapshots work after decoding.
type ModuleSource struct {
	// Name is the module or file name.
	Name string
	// Code is the module source text.
	Code string
	// TypeScript reports whether the source used erasable TypeScript syntax.
	TypeScript bool
	// LineOffset is the number of wrapper lines preceding the user source.
	LineOffset uint32
}
