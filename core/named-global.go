package core

// NamedGlobal pairs a global identifier with its HostValue.
type NamedGlobal struct {
	// Name is the global identifier.
	Name string
	// Value is the value bound to the identifier.
	Value HostValue
}
