package snapshot

// HostFunction describes a synchronous or async host-provided function.
type HostFunction struct {
	Name       string
	Length     uint32
	Snapshot   *SnapshotHooks
	Properties []HostField
}
