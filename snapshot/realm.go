package snapshot

// Realm holds the core intrinsic prototype object IDs for a VM.
type Realm struct {
	// ObjectProto is the id of Object.prototype.
	ObjectProto ID
	// FunctionProto is the id of Function.prototype.
	FunctionProto ID
	// ArrayProto is the id of Array.prototype.
	ArrayProto ID
	// Std tracks which lazy standard built-ins are installed.
	Std StdBuiltins
}
