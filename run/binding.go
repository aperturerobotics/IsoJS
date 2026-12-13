package run

// Binding is a named value made global before a program runs.
type Binding struct {
	// Name is the global's name.
	Name HostString
	// Value is the global's value in host data form.
	Value Data
}
