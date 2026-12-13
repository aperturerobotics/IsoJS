package snapshot

// FnEntry binds a registered host function in a VM's host table.
type FnEntry struct {
	Label    string
	Owner    string
	Fn       *HostFunction
	Durable  *DurableFunction
	Snapshot *SnapshotHooks
}
