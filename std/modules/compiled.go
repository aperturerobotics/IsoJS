package modules

// Compiled represents a compiled entry program ready for execution.
type Compiled struct {
	// Code is the entry program's source code.
	Code string
	// TypeScript is whether the source is TypeScript.
	TypeScript bool
	// LineOffset is the number of lines added before the source, which are
	// subtracted when a position is reported.
	LineOffset uint32
	// Hash is the hex digest of the first 8 bytes of the SHA-256 of the code.
	Hash string
}
