package snapshot

// SnapshotHooks allows a host function to encode/decode custom values during snapshot capture/restore.
type SnapshotHooks struct {
	Encode func(owner string, v HostValue) (HostValue, error)
	Decode func(owner string, v HostValue) (HostValue, error)
}
