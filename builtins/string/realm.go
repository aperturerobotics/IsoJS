package strbuiltin

// Realm holds the intrinsic prototypes of a VM.
type Realm struct {
	// ObjectProto is Object.prototype.
	ObjectProto ObjID
	// FunctionProto is Function.prototype.
	FunctionProto ObjID
	// ArrayProto is Array.prototype.
	ArrayProto ObjID
	// StringProto is String.prototype.
	StringProto ObjID
	// NumberProto is Number.prototype.
	NumberProto ObjID
	// RegExpProto is RegExp.prototype.
	RegExpProto ObjID
	// IteratorProto is the prototype shared by all iterators.
	IteratorProto ObjID
	// ArrayIteratorProto is the prototype of array iterators.
	ArrayIteratorProto ObjID
	// StringIteratorProto is the prototype of string iterators.
	StringIteratorProto ObjID
	// PromiseProto is Promise.prototype.
	PromiseProto ObjID
	// Math is the Math namespace object once Setup has run.
	Math ObjID
}
