package snapshot

// Settled holds the resolved or rejected HostValue of a completed host call.
type Settled struct {
	// Label is the call label.
	Label string
	// Owner names the module that registered the function.
	Owner string
	// OK reports that the call succeeded.
	OK bool
	// Result is the value or error the call produced.
	Result HostValue
}
