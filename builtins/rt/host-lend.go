package rt

// HostLend records an active mapping from a host buffer pointer to a VM storage object.
type HostLend struct {
	// Store is the id of the VM storage object that the host buffer is mapped to.
	Store Id
	// Buf is the host buffer lent to the storage object.
	Buf *HostBuffer
}
