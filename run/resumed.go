package run

// Resumed bundles a newly initialized Running instance with its verified bytecode hash.
type Resumed struct {
	Running  *Running
	Bytecode string
}
