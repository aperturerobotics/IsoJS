package core

// Compiled is an immutable compiled program ready to run concurrently on separate VMs.
type Compiled struct {
	// Source is the program source text.
	Source string
	// Engine is the engine that compiled the program.
	Engine Engine
}
