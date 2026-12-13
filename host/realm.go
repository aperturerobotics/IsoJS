package host

// Realm holds a VM's intrinsic objects.
type Realm struct {
	// Global is the global object.
	Global ID
	// ObjectProto is Object.prototype.
	ObjectProto ID
	// FunctionProto is Function.prototype.
	FunctionProto ID
	// ArrayProto is Array.prototype.
	ArrayProto ID
	// PromiseProto is Promise.prototype.
	PromiseProto ID
	// ErrorProto is Error.prototype.
	ErrorProto ID
	// ErrorProtos maps a native error name ("TypeError") to its prototype.
	ErrorProtos map[string]ID
}
