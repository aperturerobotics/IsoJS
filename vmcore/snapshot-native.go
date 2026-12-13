package vmcore

// SnapshotNative is a native function promises make at run time, with the
// name a snapshot knows it by.
type SnapshotNative struct {
	Name string
	Fn   NativeFn
}
