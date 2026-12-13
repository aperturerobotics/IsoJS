package vmcore

// SnapshotNative is a native function promises make at run time, with the
// name a snapshot knows it by.
type SnapshotNative struct {
	// Name is the name a snapshot knows the function by.
	Name string
	// Fn is the native function.
	Fn NativeFn
}
