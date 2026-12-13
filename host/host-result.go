package host

// HostResult is the outcome of a host function call: its value, a failure
// (Err), a value it threw (Thrown), or, for a synchronous call, work it left
// pending, whose result settles a promise the program gets (Pending).
type HostResult struct {
	Value   HostValue
	Err     *Diagnostic
	Thrown  *HostValue
	Pending <-chan HostResult
}
