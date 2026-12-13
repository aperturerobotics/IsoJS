package snapshot

// DurableFunction describes a durable host function whose in-flight state can be suspended.
type DurableFunction struct {
	// Name is the function name.
	Name string
	// Length is the declared parameter count.
	Length uint32
	// Properties are the own properties to restore.
	Properties []HostField
}
