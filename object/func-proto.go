package object

// FuncProto is a compiled function's prototype, shared by every closure of it.
// Code holds the runtime's compiled representation.
type FuncProto struct {
	// Name is the function name.
	Name string
	// Code is the compiled function, owned by the runtime.
	Code any
}
