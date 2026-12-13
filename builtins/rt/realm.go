package rt

// Realm holds the well-known built-in prototypes and constructors for a VM instance.
type Realm struct {
	Global              Id
	ObjectProto         Id
	FunctionProto       Id
	ArrayProto          Id
	ErrorProto          Id
	TypeErrorProto      Id
	RangeErrorProto     Id
	SyntaxErrorProto    Id
	ReferenceErrorProto Id
	AggregateErrorProto Id
	URIErrorProto       Id
	BooleanProto        Id
	SymbolProto         Id
	MapProto            Id
	SetProto            Id
	WeakMapProto        Id
	WeakSetProto        Id
	RegExpProto         Id
	IterProto           Id
	ArrayBufferProto    Id
	DataViewProto       Id
	TypedProtos         map[Elem]Id
	MathObj             Id
	JSONObj             Id
	CryptoObj           Id
	TextEncoderProto    Id
	TextDecoderProto    Id
}

// TypedProto returns the prototype Id for the given Elem kind.
func (r *Realm) TypedProto(e Elem) Id {
	if e == ElemArrayBuffer {
		return r.ArrayBufferProto
	}
	if e == ElemDataView {
		return r.DataViewProto
	}
	return r.TypedProtos[e]
}
