package hostfunc

// SnapshotHooks holds encode and decode callbacks for preserving host functions across snapshots.
type SnapshotHooks struct {
	Encode SnapshotEncode
	Decode SnapshotDecode
}
