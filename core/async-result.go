package core

// AsyncResult is delivered on Returned.Pending when an async host call finishes.
type AsyncResult struct {
	// Value is the value the call produced.
	Value HostValue
	// Err is the error the call failed with.
	Err error
}
