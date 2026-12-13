package snapshot

// Settled holds the resolved or rejected HostValue of a completed host call.
type Settled struct {
	Label  string
	Owner  string
	OK     bool
	Result HostValue
}
