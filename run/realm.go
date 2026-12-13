package run

// Realm holds the intrinsic objects every run starts with.
type Realm struct {
	// ObjectProto is Object.prototype.
	ObjectProto ID
	// FunctionProto is Function.prototype.
	FunctionProto ID
	// ArrayProto is Array.prototype.
	ArrayProto ID
	// PromiseProto is Promise.prototype.
	PromiseProto ID
	// ErrorProto is Error.prototype.
	ErrorProto ID
	// TypeErrorProto is TypeError.prototype.
	TypeErrorProto ID
	// RangeErrorProto is RangeError.prototype.
	RangeErrorProto ID
	// ReferenceErrorProto is ReferenceError.prototype.
	ReferenceErrorProto ID
	// SyntaxErrorProto is SyntaxError.prototype.
	SyntaxErrorProto ID
	// ErrorCtors maps each Error constructor to the prototype its instances get.
	ErrorCtors map[ID]ID
}
