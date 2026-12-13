package reach

// Value represents a VM runtime value for reachability tracing.
type Value struct {
	Kind      ValueKind
	Obj       Id
	Str       StrId
	BigOnHeap bool
}
