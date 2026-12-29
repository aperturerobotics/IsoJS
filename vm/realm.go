package vm

// Realm holds the intrinsic objects of a VM.
type Realm struct {
	// ObjectProto is Object.prototype.
	ObjectProto Id
	// FunctionProto is Function.prototype.
	FunctionProto Id
	// ArrayProto is Array.prototype.
	ArrayProto Id
	// StringProto is String.prototype.
	StringProto Id
	// NumberProto is Number.prototype.
	NumberProto Id
	// BooleanProto is Boolean.prototype.
	BooleanProto Id
	// SymbolProto is Symbol.prototype.
	SymbolProto Id
	// ErrorProto is Error.prototype.
	ErrorProto Id
	// TypeErrorProto is TypeError.prototype.
	TypeErrorProto Id
	// RangeErrorProto is RangeError.prototype.
	RangeErrorProto Id
	// SyntaxErrorProto is SyntaxError.prototype.
	SyntaxErrorProto Id
	// ReferenceErrorProto is ReferenceError.prototype.
	ReferenceErrorProto Id
	// AggregateErrorProto is AggregateError.prototype.
	AggregateErrorProto Id
	// PromiseProto is Promise.prototype.
	PromiseProto Id
	// PromiseThen is the Promise.prototype.then function, which the VM compares
	// against to detect an unmodified then.
	PromiseThen Id
	// FunctionCall is Function.prototype.call, which the call instruction
	// runs on a plain closure receiver as a call of that closure.
	FunctionCall Id
	// FunctionApply is Function.prototype.apply, which the call
	// instruction runs on a plain closure receiver with an array or no
	// argument list as a call of that closure.
	FunctionApply Id
	// MapProto is Map.prototype.
	MapProto Id
	// SetProto is Set.prototype.
	SetProto Id
	// GeneratorProto is the generator object prototype.
	GeneratorProto Id
	// ArgumentsValues is the shared values function of arguments objects.
	ArgumentsValues Id
	// ArrayValues is Array.prototype.values; an array whose Symbol.iterator
	// is still this function is iterated by the VM directly.
	ArrayValues Id
	// ArrayToString is the arrays' built-in toString, which, as their
	// join does, an operator's conversion looks through to the elements
	// (see convertsByCall).
	ArrayToString Id
	// ArrayJoin is Array.prototype.join (see ArrayToString).
	ArrayJoin Id
	// ObjectEntries is Object.entries, whose for-of loop over a data object
	// OpJumpIfEntries steps without building its pairs.
	ObjectEntries Id
	// IterNext is the built-in iterators' next on IterProto; while it and
	// ArrayValues stay in place, the VM steps arrays' iterators itself.
	IterNext Id
	// AsyncGeneratorProto is the async generator object prototype.
	AsyncGeneratorProto Id
	// AsyncGenNext is AsyncGenerator.prototype.next; a for await whose
	// record holds it steps the generator without a promise (stepDirect).
	AsyncGenNext Id
	// GeneratorFunctionProto is GeneratorFunction.prototype.
	GeneratorFunctionProto Id
	// AsyncFunctionProto is AsyncFunction.prototype.
	AsyncFunctionProto Id
	// AsyncGeneratorFunctionProto is AsyncGeneratorFunction.prototype.
	AsyncGeneratorFunctionProto Id
	// AsyncFromSyncProto is the prototype of async from sync iterator objects.
	AsyncFromSyncProto Id
	// AsyncIterProto is %AsyncIteratorPrototype%, whose
	// [Symbol.asyncIterator] returns this.
	AsyncIterProto Id
	// IterProto is Iterator.prototype.
	IterProto Id

	// URIErrorProto is the prototype of errors thrown by the URI functions.
	URIErrorProto Id
	// BytesProtos holds the prototype of each byte view kind, indexed by its
	// element code: the typed arrays, ArrayBuffer, and DataView.
	BytesProtos [NumByteKinds]Id
	// BytesCtors holds the constructor of each typed array kind, indexed as
	// BytesProtos is, so a built-in knows one whatever the program does to the
	// constructor property. ArrayBuffer's and DataView's entries stay NoID.
	BytesCtors [NumByteKinds]Id
	// DecoderProto is TextDecoder.prototype.
	DecoderProto Id
	// RegExpProto is RegExp.prototype. The RegExp built-in installs its methods.
	RegExpProto Id
	// BigIntProto is BigInt.prototype, or NoID until builtins/bigint is set up.
	BigIntProto Id
	// URLProto is URL.prototype, or NoID until builtins/web is set up.
	URLProto Id
	// SearchParamsProto is URLSearchParams.prototype, or NoID until
	// builtins/web is set up.
	SearchParamsProto Id
	// HeadersProto is Headers.prototype, or NoID until builtins/web is set up.
	HeadersProto Id
	// BufferProto is the Node Buffer prototype, or NoID until builtins/buffer is set up.
	BufferProto Id
	// IterHelperProto is %IteratorHelperPrototype%, or NoID until the iterator
	// helpers are set up.
	IterHelperProto Id
	// IterHelperNext is the built-in next method installed on IterHelperProto,
	// or NoID until the iterator helpers are set up.
	IterHelperNext Id
	// DateProto is Date.prototype, or NoID until builtins/date is set up.
	DateProto Id
	// MathObj is the Math namespace, or NoID until installed;
	// Object.prototype.toString tags it.
	MathObj Id
	// JSONObj is the JSON namespace, or NoID until installed;
	// Object.prototype.toString tags it.
	JSONObj Id
	// CryptoObj is the crypto global, or NoID until installed;
	// Object.prototype.toString tags it.
	CryptoObj Id
	// EncoderProto is TextEncoder.prototype, or NoID until installed;
	// Object.prototype.toString tags it and its instances.
	EncoderProto Id
}
