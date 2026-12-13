package host

// GlobalEntry is one host global: its name and value.
type GlobalEntry struct {
	// Name is the global name.
	Name string
	// Value is the global value.
	Value HostValue
}
