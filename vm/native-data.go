package vm

// NativeData holds a native function pointer and optional bound data value.
type NativeData struct {
	// Fn runs a function that has no Host. Exactly one of Fn and Host is
	// set; callers run a native through Vm.callNativeData, which picks it.
	Fn NativeFn
	// Host runs a function made by NativeFunction. It returns a value and an
	// error rather than a Res, so a call instruction pushes or throws its
	// result directly, and the function needs no wrapper closure.
	Host HostFn
	// Data is the value CalleeData returns.
	Data Value
	// Name is the function's virtual name property.
	Name string
	// Length is the function's virtual length property.
	Length int
	// BorrowsArgs marks a host function that reads its argument slice only
	// during the call and never after it calls another function, JavaScript
	// or native, whose frames reuse that stack; to read past such a call it
	// takes a copy first (Vm.OwnArgs, or Conversions.Converted). A call
	// instruction then passes a view of the caller's operand stack as the
	// arguments instead of copying them, so the function must not keep the
	// slice or push onto the stack. Only a function with Host set carries it.
	BorrowsArgs bool
	// Fast runs a borrowing host function's common case, when set, from a
	// call instruction (see FastFn); Host runs every case Fast declines.
	Fast FastFn
	// Resolver marks a promise's resolve or reject function, which a
	// settling call (CallSettling) runs uncounted.
	Resolver bool
}
