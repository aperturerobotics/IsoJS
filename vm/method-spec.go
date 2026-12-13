package vm

// MethodSpec describes a built-in method installed by Methods.
type MethodSpec struct {
	// Name is the method's name.
	Name string
	// Length is the method's declared length.
	Length int
	// Fn is the host function that implements the method.
	Fn HostFn
}
