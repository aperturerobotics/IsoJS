package run

// Code represents a program to run: either source text or a Compiled artifact.
type Code struct {
	// Kind says whether Source or Compiled holds the program.
	Kind CodeKind
	// Source is the program text when Kind is CodeKindSource.
	Source string
	// Compiled is the compiled artifact when Kind is CodeKindCompiled.
	Compiled *Compiled
}
