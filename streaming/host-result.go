package streaming

// HostResult represents either a resolved HostValue or a rejected HostValue error.
type HostResult struct {
	// Value is the returned value when Err is nil.
	Value HostValue
	// Err is the thrown value, or nil for a normal return.
	Err *HostValue
}

// IsErr reports whether the result is a rejection.
func (r HostResult) IsErr() bool { return r.Err != nil }
