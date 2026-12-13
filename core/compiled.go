package core

// Compiled is an immutable compiled program ready to run concurrently on separate VMs.
type Compiled struct {
	Source string
	Engine Engine
}
