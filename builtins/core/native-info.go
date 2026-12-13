package core

// NativeInfo holds metadata for a native function object.
type NativeInfo struct {
	// Fn is the Go function that implements the native function.
	Fn NativeFunc
	// Data is the value supplied when the function was created.
	Data Value
	// Name is the atom for the function's name.
	Name Atom
	// Length is the function's declared parameter count.
	Length uint8
	// Ctor reports whether the function can be called as a constructor.
	Ctor bool
	// Fast tags math functions eligible for fast-path dispatch.
	Fast FastMath
}
