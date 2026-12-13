package run

// Resumed bundles a newly initialized Running instance with its verified bytecode hash.
type Resumed struct {
	// Running is the prepared run.
	Running *Running
	// Bytecode is the hash of the bytecode the saved source compiled to.
	Bytecode string
}
