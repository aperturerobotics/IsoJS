package ops

// Realm holds the built-in prototypes the operations fall back on.
type Realm struct {
	// ObjectProto is the id of the object prototype.
	ObjectProto ID
	// FunctionProto is the id of the function prototype.
	FunctionProto ID
	// ArrayProto is the id of the array prototype.
	ArrayProto ID
	// StringProto is the id of the string prototype.
	StringProto ID
	// NumberProto is the id of the number prototype.
	NumberProto ID
	// BooleanProto is the id of the boolean prototype.
	BooleanProto ID
	// SymbolProto is the id of the symbol prototype.
	SymbolProto ID
	// BigIntProto is the id of the BigInt prototype.
	BigIntProto ID
	// ErrorProto is the id of the Error prototype.
	ErrorProto ID
	// PromiseProto is the id of the promise prototype.
	PromiseProto ID
	// MapProto is the id of the Map prototype.
	MapProto ID
	// SetProto is the id of the Set prototype.
	SetProto ID
	// IterProto is the id of the iterator prototype.
	IterProto ID
	// GeneratorProto is the id of the generator prototype.
	GeneratorProto ID
	// AsyncGeneratorProto is the id of the async generator prototype.
	AsyncGeneratorProto ID
	// AsyncFromSyncProto is the id of the async-from-sync iterator prototype.
	AsyncFromSyncProto ID
	// URLProto is the id of the URL prototype.
	URLProto ID
	// BigIntLoaded records that a BigInt's property has been read, so the
	// BigInt prototype is in use.
	BigIntLoaded bool
}
