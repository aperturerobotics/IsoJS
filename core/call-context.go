package core

// CallContext carries per-invocation metadata for a host function call.
type CallContext struct {
	// Run is the run the call belongs to.
	Run *Run
	// Location is the call's line and column in the program, when the engine knows it.
	Location *Location
}
