package run

// NativeData describes a native function object.
type NativeData struct {
	Name string
	Ctor bool
	// Companion marks a built-in accessor half that serves receivers of its own kind.
	Companion bool
	Fn        NativeFunc
}
