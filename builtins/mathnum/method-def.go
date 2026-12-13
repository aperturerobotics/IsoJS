package builtins

// MethodDef binds a method name, arity, and native implementation.
type MethodDef struct {
	// Name is the property name of the method.
	Name string
	// Length is the method's length property, its declared arity.
	Length int
	// Fn is the native implementation.
	Fn NativeFn
}
