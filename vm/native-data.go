package vm

// NativeData holds a native function pointer and optional bound data value.
type NativeData struct {
	Fn   NativeFn
	Data Value
	Name string
}
