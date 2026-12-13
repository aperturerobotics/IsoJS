package snapshot

// GlobalBinding pairs a global variable name with its HostValue.
type GlobalBinding struct {
	// Name is the global variable name.
	Name string
	// Value is the value bound to it.
	Value HostValue
}
