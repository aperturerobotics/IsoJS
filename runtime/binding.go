package runtime

// Binding pairs a read-only binding name with its Data value.
type Binding struct {
	// Name is the global name.
	Name HostString
	// Value is the global value.
	Value Data
}
