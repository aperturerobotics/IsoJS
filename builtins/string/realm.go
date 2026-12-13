package strbuiltin

// Realm holds the intrinsic prototypes of a VM.
type Realm struct {
	ObjectProto         ObjID
	FunctionProto       ObjID
	ArrayProto          ObjID
	StringProto         ObjID
	NumberProto         ObjID
	RegExpProto         ObjID
	IteratorProto       ObjID
	ArrayIteratorProto  ObjID
	StringIteratorProto ObjID
	PromiseProto        ObjID
	// Math is the Math namespace object once Setup has run.
	Math ObjID
}
