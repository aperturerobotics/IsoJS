package reach

// Value represents a VM runtime value for reachability tracing.
type Value struct {
	// Kind is the representation of the value.
	Kind ValueKind
	// Obj is the heap object, for an object or a heap BigInt.
	Obj Id
	// Str is the string, for a string.
	Str StrId
	// BigOnHeap is set when a BigInt value lives on the heap.
	BigOnHeap bool
}
