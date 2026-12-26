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
	// Resolver says which of a promise's resolve and reject functions this is,
	// if either. A settling call (CallSettling) runs both uncounted.
	Resolver ResolverKind
	// Settled is set by the first call to either function of a resolver pair,
	// which share it. Other functions leave it nil.
	Settled *bool
}

// ResolverKind tells a promise's resolve and reject functions apart from each
// other and from other native functions.
type ResolverKind uint8

const (
	// ResolverNone is a function that is not a promise's resolver.
	ResolverNone ResolverKind = iota
	// ResolverResolve is a promise's resolve function.
	ResolverResolve
	// ResolverReject is a promise's reject function.
	ResolverReject
)

// host returns the function a resolver of kind k runs, or nil for ResolverNone.
func (k ResolverKind) host() HostFn {
	switch k {
	case ResolverResolve:
		return resolvePromiseFn
	case ResolverReject:
		return rejectPromiseFn
	default:
		return nil
	}
}
