package streaming

// HostResult represents either a resolved HostValue or a rejected HostValue error.
type HostResult struct {
	Value HostValue
	Err   *HostValue
}

// IsErr reports whether the result is a rejection.
func (r HostResult) IsErr() bool { return r.Err != nil }
