package rt

// Realm holds the well-known built-in prototypes and constructors for a VM instance.
type Realm struct {
	// Global is the id of the global object.
	Global Id
	// ObjectProto is the id of Object.prototype.
	ObjectProto Id
	// FunctionProto is the id of Function.prototype.
	FunctionProto Id
	// ArrayProto is the id of Array.prototype.
	ArrayProto Id
	// ErrorProto is the id of Error.prototype.
	ErrorProto Id
	// TypeErrorProto is the id of TypeError.prototype.
	TypeErrorProto Id
	// RangeErrorProto is the id of RangeError.prototype.
	RangeErrorProto Id
	// SyntaxErrorProto is the id of SyntaxError.prototype.
	SyntaxErrorProto Id
	// ReferenceErrorProto is the id of ReferenceError.prototype.
	ReferenceErrorProto Id
	// AggregateErrorProto is the id of AggregateError.prototype.
	AggregateErrorProto Id
	// URIErrorProto is the id of URIError.prototype.
	URIErrorProto Id
	// BooleanProto is the id of Boolean.prototype.
	BooleanProto Id
	// SymbolProto is the id of Symbol.prototype.
	SymbolProto Id
	// MapProto is the id of Map.prototype.
	MapProto Id
	// SetProto is the id of Set.prototype.
	SetProto Id
	// WeakMapProto is the id of WeakMap.prototype.
	WeakMapProto Id
	// WeakSetProto is the id of WeakSet.prototype.
	WeakSetProto Id
	// RegExpProto is the id of RegExp.prototype.
	RegExpProto Id
	// IterProto is the id of the prototype shared by built-in iterators.
	IterProto Id
	// ArrayBufferProto is the id of ArrayBuffer.prototype.
	ArrayBufferProto Id
	// DataViewProto is the id of DataView.prototype.
	DataViewProto Id
	// TypedProtos maps each typed array element kind to the id of its prototype.
	TypedProtos map[Elem]Id
	// MathObj is the id of the Math object.
	MathObj Id
	// JSONObj is the id of the JSON object.
	JSONObj Id
	// CryptoObj is the id of the crypto object.
	CryptoObj Id
	// TextEncoderProto is the id of TextEncoder.prototype.
	TextEncoderProto Id
	// TextDecoderProto is the id of TextDecoder.prototype.
	TextDecoderProto Id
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
