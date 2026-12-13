package ops

// Realm holds the built-in prototypes the operations fall back on.
type Realm struct {
	ObjectProto         ID
	FunctionProto       ID
	ArrayProto          ID
	StringProto         ID
	NumberProto         ID
	BooleanProto        ID
	SymbolProto         ID
	BigIntProto         ID
	ErrorProto          ID
	PromiseProto        ID
	MapProto            ID
	SetProto            ID
	IterProto           ID
	GeneratorProto      ID
	AsyncGeneratorProto ID
	AsyncFromSyncProto  ID
	URLProto            ID
	// BigIntLoaded records that a BigInt's property has been read, so the
	// BigInt prototype is in use.
	BigIntLoaded bool
}
