package run

// Binding is a named value made global before a program runs.
type Binding struct {
	Name  HostString
	Value Data
}
