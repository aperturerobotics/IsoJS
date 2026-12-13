package runtime

// Binding pairs a read-only binding name with its Data value.
type Binding struct {
	Name  HostString
	Value Data
}
