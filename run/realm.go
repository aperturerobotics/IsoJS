package run

// Realm holds the intrinsic objects every run starts with.
type Realm struct {
	ObjectProto         ID
	FunctionProto       ID
	ArrayProto          ID
	PromiseProto        ID
	ErrorProto          ID
	TypeErrorProto      ID
	RangeErrorProto     ID
	ReferenceErrorProto ID
	SyntaxErrorProto    ID
	// ErrorCtors maps each Error constructor to the prototype its instances get.
	ErrorCtors map[ID]ID
}
