package modules

import (
	_ "embed"
)

// PreparedEntry is an entry program whose imports are discovered, compiled and cached, ready to run any number of
// times.
type PreparedEntry struct {
	name       string
	code       string
	lineOffset uint32
	typescript bool
	hasTLA     bool
	// StaticImports are the specifiers of the entry's static imports.
	StaticImports []string
	// LoadedCount is how many modules and values its graph loaded.
	LoadedCount int
}

// Name returns the entry's canonical name.
func (e *PreparedEntry) Name() string { return e.name }

// Code returns the lowered entry program: plain JavaScript that calls the module runtime for its imports.
func (e *PreparedEntry) Code() string { return e.code }

// IsTypeScript reports whether the entry is TypeScript.
func (e *PreparedEntry) IsTypeScript() bool { return e.typescript }

// HasTLA reports whether the entry has top-level await, directly or through an import.
func (e *PreparedEntry) HasTLA() bool { return e.hasTLA }

// LineOffset returns the wrapper lines prepended before the entry's body, subtracted when reporting a position.
func (e *PreparedEntry) LineOffset() uint32 { return e.lineOffset }

// Compile compiles the lowered entry once, for Runtime.ExecuteWith or a repeated run.
func (e *PreparedEntry) Compile(rt *Runtime) (Compiled, *Diagnostic) {
	return rt.CompileWith(e.code, CompileOptions{TypeScript: e.typescript, LineOffset: e.lineOffset})
}

// ProgramOptions returns the options a run of this entry needs.
func (e *PreparedEntry) ProgramOptions() ProgramOptions {
	return ProgramOptions{TypeScript: e.typescript}
}
