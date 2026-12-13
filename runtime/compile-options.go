package runtime

// CompileOptions configures source compilation for Runtime.CompileWith and
// Runtime.CompileModuleWith.
type CompileOptions struct {
	typescript bool
	lineOffset uint32
}

// NewCompileOptions returns default CompileOptions (plain JavaScript, offset 0).
func NewCompileOptions() CompileOptions {
	return CompileOptions{}
}

// Typescript returns a copy of CompileOptions with TypeScript mode enabled or disabled.
func (o CompileOptions) Typescript(enabled bool) CompileOptions {
	o.typescript = enabled
	return o
}

// IsTypescript reports whether erasable TypeScript mode is enabled.
func (o CompileOptions) IsTypescript() bool {
	return o.typescript
}

// LineOffset returns a copy of CompileOptions with the wrapper line offset set.
func (o CompileOptions) LineOffset(lines uint32) CompileOptions {
	o.lineOffset = lines
	return o
}

// GetLineOffset returns the line offset applied to diagnostics.
func (o CompileOptions) GetLineOffset() uint32 {
	return o.lineOffset
}
