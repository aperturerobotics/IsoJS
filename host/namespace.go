package host

// Namespace is a host namespace: its functions are found by path when the
// program calls them, rather than crossing up front.
type Namespace struct {
	// Name is the namespace path.
	Name string
	// Resolve finds the function at a path under the namespace.
	Resolve func(path []HostString) Resolved
	// Keys lists the names directly under a path, or what listing them threw.
	Keys func(path []HostString) ([]HostString, *HostValue)
}
