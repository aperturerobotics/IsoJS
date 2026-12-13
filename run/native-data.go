package run

// NativeData describes a native function object.
type NativeData struct {
	// Name is the function's name.
	Name string
	// Ctor is true when the function can be constructed with new.
	Ctor bool
	// Companion marks a built-in accessor half that serves receivers of its own kind.
	Companion bool
	// Fn is the Go function the call runs.
	Fn NativeFunc
}
