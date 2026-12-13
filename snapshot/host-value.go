package snapshot

// HostValue represents a value crossing between the host and the JS VM.
type HostValue struct {
	// Kind selects which of the remaining fields is populated.
	Kind HostValueKind
	// Bool is the value when Kind is HostValBool.
	Bool bool
	// Num is the value when Kind is HostValNumber, or the time value when Kind is HostValDate.
	Num float64
	// Str is the value when Kind is HostValString.
	Str HostString
	// Array holds the elements; nil elements represent sparse array holes.
	Array []*HostValue // nil elements represent sparse array holes
	// Object holds the own properties of an object.
	Object []HostField
	// Map holds the entries of a Map.
	Map []HostMapEntry
	// Set holds the members of a Set.
	Set []HostValue
	// Err is the error payload.
	Err *HostError
	// Failure is the failure payload.
	Failure *HostFailure
	// RegExpSource is the pattern of a regular expression.
	RegExpSource HostString
	// RegExpFlags are the flags of a regular expression.
	RegExpFlags string
	// URLHref is the serialized URL.
	URLHref string
	// Pairs are the name and value pairs of search params or headers.
	Pairs [][2]string
	// Bytes is the content of a byte string, buffer or response body.
	Bytes []byte
	// TypedArr is the typed array payload.
	TypedArr *TypedArray
	// Fn is the function payload.
	Fn *HostFunction
	// Durable is the durable function payload.
	Durable *DurableFunction
	// Namespace is the module namespace payload.
	Namespace *Namespace
}
