package host

// NativeFn is a built-in function object's payload.
type NativeFn struct {
	Name   string
	Length uint32
	Fn     NativeFunc
	// Data holds values the function closes over, kept reachable by the collector.
	Data []Value
	// Ctor marks a function that may be called with new.
	Ctor bool
}
