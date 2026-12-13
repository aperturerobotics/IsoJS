package core

// Realm stores the well-known prototype IDs and standard library prototypes.
type Realm struct {
	ObjectProto            ID
	FunctionProto          ID
	ArrayProto             ID
	StringProto            ID
	NumberProto            ID
	BooleanProto           ID
	SymbolProto            ID
	ErrorProto             ID
	TypeErrorProto         ID
	RangeErrorProto        ID
	SyntaxErrorProto       ID
	ReferenceErrorProto    ID
	AggregateErrorProto    ID
	PromiseProto           ID
	MapProto               ID
	SetProto               ID
	IterProto              ID
	GeneratorProto         ID
	GeneratorFunctionProto ID
	ArgumentsValues        ID
	Std                    StdProtos
}
