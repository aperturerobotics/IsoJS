package rt

// HostLend records an active mapping from a host buffer pointer to a VM storage object.
type HostLend struct {
	Store Id
	Buf   *HostBuffer
}
