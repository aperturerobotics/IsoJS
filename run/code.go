package run

// Code represents a program to run: either source text or a Compiled artifact.
type Code struct {
	Kind     CodeKind
	Source   string
	Compiled *Compiled
}
