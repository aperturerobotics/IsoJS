package host

// HostResult is the outcome of a host function call: its value, a failure
// (Err), a value it threw (Thrown), or, for a synchronous call, work it left
// pending, whose result settles a promise the program gets (Pending).
type HostResult struct {
	// Value is the result value.
	Value HostValue
	// Err is the failure, or nil on success.
	Err *Diagnostic
	// Thrown is a value to throw as is, or nil.
	Thrown *HostValue
	// Pending delivers the result later when the call has not finished.
	Pending <-chan HostResult
}
