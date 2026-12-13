package snapshot

// HostValue represents a value crossing between the host and the JS VM.
type HostValue struct {
	Kind         HostValueKind
	Bool         bool
	Num          float64
	Str          HostString
	Array        []*HostValue // nil elements represent sparse array holes
	Object       []HostField
	Map          []HostMapEntry
	Set          []HostValue
	Err          *HostError
	Failure      *HostFailure
	RegExpSource HostString
	RegExpFlags  string
	URLHref      string
	Pairs        [][2]string
	Bytes        []byte
	TypedArr     *TypedArray
	Fn           *HostFunction
	Durable      *DurableFunction
	Namespace    *Namespace
}
