package streaming

// NamedMethod pairs a JavaScript property name with its HostFunction.
type NamedMethod struct {
	// Name is the method name.
	Name string
	// Func is the method function.
	Func *HostFunction
}
