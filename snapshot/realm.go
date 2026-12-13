package snapshot

// Realm holds the core intrinsic prototype object IDs for a VM.
type Realm struct {
	ObjectProto   ID
	FunctionProto ID
	ArrayProto    ID
	Std           StdBuiltins
}
