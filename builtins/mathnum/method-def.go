package builtins

// MethodDef binds a method name, arity, and native implementation.
type MethodDef struct {
	Name   string
	Length int
	Fn     NativeFn
}
