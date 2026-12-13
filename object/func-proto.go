package object

// FuncProto is a compiled function's prototype, shared by every closure of it.
// Code holds the runtime's compiled representation.
type FuncProto struct {
	Name string
	Code any
}
