package host

// NativeFn is a built-in function object's payload.
type NativeFn struct {
	// Name is the function name.
	Name string
	// Length is the declared parameter count.
	Length uint32
	// Fn is the implementation.
	Fn NativeFunc
	// Data holds values the function closes over, kept reachable by the collector.
	Data []Value
	// Ctor marks a function that may be called with new.
	Ctor bool
}
