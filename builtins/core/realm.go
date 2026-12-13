package core

// Realm stores the well-known prototype IDs and standard library prototypes.
type Realm struct {
	// ObjectProto is Object.prototype.
	ObjectProto ID
	// FunctionProto is Function.prototype.
	FunctionProto ID
	// ArrayProto is Array.prototype.
	ArrayProto ID
	// StringProto is String.prototype.
	StringProto ID
	// NumberProto is Number.prototype.
	NumberProto ID
	// BooleanProto is Boolean.prototype.
	BooleanProto ID
	// SymbolProto is Symbol.prototype.
	SymbolProto ID
	// ErrorProto is Error.prototype.
	ErrorProto ID
	// TypeErrorProto is TypeError.prototype.
	TypeErrorProto ID
	// RangeErrorProto is RangeError.prototype.
	RangeErrorProto ID
	// SyntaxErrorProto is SyntaxError.prototype.
	SyntaxErrorProto ID
	// ReferenceErrorProto is ReferenceError.prototype.
	ReferenceErrorProto ID
	// AggregateErrorProto is AggregateError.prototype.
	AggregateErrorProto ID
	// PromiseProto is Promise.prototype.
	PromiseProto ID
	// MapProto is Map.prototype.
	MapProto ID
	// SetProto is Set.prototype.
	SetProto ID
	// IterProto is Iterator.prototype.
	IterProto ID
	// GeneratorProto is the generator prototype.
	GeneratorProto ID
	// GeneratorFunctionProto is GeneratorFunction.prototype.
	GeneratorFunctionProto ID
	// ArgumentsValues is the shared function behind the values iterator of
	// arguments objects.
	ArgumentsValues ID
	// Std holds the standard-library prototype IDs beyond these slots.
	Std StdProtos
}
