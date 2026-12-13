package date

// MethodSpec describes a native method to attach to an object.
type MethodSpec struct {
	// Name is the property name of the method.
	Name string
	// Length is the length property of the function.
	Length int
	// Fn is the native function.
	Fn NativeFn
}
