package hostfunc

// HostResult is the outcome of a host function call: either a returned Value or a Thrown value.
type HostResult struct {
	Value  HostValue
	Thrown *HostValue
}

// IsErr reports whether the HostResult represents a thrown value.
func (r HostResult) IsErr() bool { return r.Thrown != nil }
