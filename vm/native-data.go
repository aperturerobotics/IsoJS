package vm

// NativeData holds a native function pointer and optional bound data value.
type NativeData struct {
	// Fn runs the function.
	Fn NativeFn
	// Host is the HostFn that Fn wraps, for functions made by NativeFunction;
	// nil otherwise. A call instruction runs Host directly, skipping the Res
	// that Fn builds only for the caller to take apart again.
	Host HostFn
	// Data is the value CalleeData returns.
	Data Value
	// Name is the function's virtual name property.
	Name string
	// Length is the function's virtual length property.
	Length int
	// BorrowsArgs marks a host function that reads its argument slice only
	// during the call and calls no other function, JavaScript or native. A
	// call instruction then hands the slice's block back to the argument slab
	// when the call returns, so the next call reuses it instead of cutting new
	// values.
	BorrowsArgs bool
}
