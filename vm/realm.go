package vm

// Realm holds the intrinsic objects of a VM.
type Realm struct {
	ObjectProto         Id
	FunctionProto       Id
	ArrayProto          Id
	StringProto         Id
	NumberProto         Id
	BooleanProto        Id
	SymbolProto         Id
	ErrorProto          Id
	TypeErrorProto      Id
	RangeErrorProto     Id
	SyntaxErrorProto    Id
	ReferenceErrorProto Id
	AggregateErrorProto Id
	PromiseProto        Id
	PromiseThen         Id
	MapProto            Id
	SetProto            Id
	GeneratorProto      Id
	ArgumentsValues     Id
	// ArrayValues is Array.prototype.values; an array whose Symbol.iterator
	// is still this function is iterated by the VM directly.
	ArrayValues                 Id
	AsyncGeneratorProto         Id
	GeneratorFunctionProto      Id
	AsyncFunctionProto          Id
	AsyncGeneratorFunctionProto Id
	AsyncFromSyncProto          Id
	// AsyncIterProto is %AsyncIteratorPrototype%, whose
	// [Symbol.asyncIterator] returns this.
	AsyncIterProto Id
	IterProto      Id

	// URIErrorProto is the prototype of errors thrown by the URI functions.
	URIErrorProto Id
	// BytesProtos holds the prototype of each byte view kind, indexed by its
	// element code: the typed arrays, ArrayBuffer, and DataView.
	BytesProtos [NumByteKinds]Id
	// DecoderProto is TextDecoder.prototype.
	DecoderProto Id
	// RegExpProto is RegExp.prototype. The RegExp built-in installs its methods.
	RegExpProto Id
	// BigIntProto is BigInt.prototype, or NoID until builtins/bigint is set up.
	BigIntProto Id
	// BufferProto is the Node Buffer prototype, or NoID until builtins/buffer is set up.
	BufferProto Id
	// IterHelperProto is %IteratorHelperPrototype%, or NoID until the iterator
	// helpers are set up.
	IterHelperProto Id
	// DateProto is Date.prototype, or NoID until builtins/date is set up.
	DateProto Id
	// MathObj and JSONObj are the Math and JSON namespaces, or NoID until
	// installed; Object.prototype.toString tags them and their heirs.
	MathObj Id
	JSONObj Id
}
