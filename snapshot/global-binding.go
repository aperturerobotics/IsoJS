package snapshot

// GlobalBinding pairs a global variable name with its HostValue.
type GlobalBinding struct {
	Name  string
	Value HostValue
}
