package foundation

// Kept holds Data on behalf of a host (such as metadata or durable call payloads).
type Kept struct {
	// Data is the retained data.
	Data Data
}

// NewKept wraps d in a Kept container.
func NewKept(d Data) Kept {
	return Kept{Data: d}
}

// IntoInner extracts the wrapped Data and resets the Kept container to DataNull.
func (k *Kept) IntoInner() Data {
	inner := k.Data
	k.Data = NullData()
	return inner
}
