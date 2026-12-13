package vm

// HostTask represents a settled host promise ready to be delivered to the VM inbox.
type HostTask struct {
	Promise    Id
	Settlement Settlement
}
