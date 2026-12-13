package core

// AsyncResult is delivered on Returned.Pending when an async host call finishes.
type AsyncResult struct {
	Value HostValue
	Err   error
}
