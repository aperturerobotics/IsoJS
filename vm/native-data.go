package vm

// NativeData holds a native function pointer and optional bound data value.
type NativeData struct {
	// Fn runs the function.
	Fn NativeFn
	// Data is the value CalleeData returns.
	Data Value
	// Name is the function's virtual name property.
	Name string
	// Length is the function's virtual length property.
	Length int
}
