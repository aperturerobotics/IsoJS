package snapshot

// HostFunction describes a synchronous or async host-provided function.
type HostFunction struct {
	// Name is the function name.
	Name string
	// Length is the declared parameter count.
	Length uint32
	// Snapshot holds the optional hooks that encode and decode values it owns.
	Snapshot *SnapshotHooks
	// Properties are the own properties.
	Properties []HostField
}
