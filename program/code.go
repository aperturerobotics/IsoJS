package program

// Code represents source code to be compiled and executed by a Runtime.
type Code struct {
	// Source is the program source text.
	Source string
	// TypeScript reports whether the source is TypeScript.
	TypeScript bool
}
