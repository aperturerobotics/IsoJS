package vm

// MethodSpec describes a built-in method installed by Methods.
type MethodSpec struct {
	// Name is the method's name.
	Name string
	// Length is the method's declared length.
	Length int
	// Fn is the host function that implements the method.
	Fn HostFn
	// BorrowsArgs sets NativeData.BorrowsArgs on the method's function.
	BorrowsArgs bool
	// Fast sets NativeData.Fast on a borrowing method's function.
	Fast FastFn
}
