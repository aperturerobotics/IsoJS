package runtime

// GlobalEntry pairs a global name with its HostValue.
type GlobalEntry struct {
	// Name is the global name.
	Name string
	// Value is the global value.
	Value HostValue
}
