package strbuiltin

// MethodSpec describes one native method of a table installed by Methods.
type MethodSpec struct {
	// Name is the property key the method is installed under.
	Name string
	// Length is the length property of the method, the number of declared
	// parameters.
	Length int
	// Fn is the native function that implements the method.
	Fn NativeFunc
}
