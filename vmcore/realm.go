package vmcore

import (
	"github.com/aperturerobotics/isojs/value"
)

// Realm holds the ids of the intrinsic prototypes.
type Realm struct {
	// ObjectProto is the id of the object prototype.
	ObjectProto value.Id
	// ArrayProto is the id of the array prototype.
	ArrayProto value.Id
	// FunctionProto is the id of the function prototype, itself callable.
	FunctionProto value.Id
	// PromiseProto is the id of the promise prototype.
	PromiseProto value.Id
	// ErrorProto is the id of the Error prototype.
	ErrorProto value.Id
	// TypeErrorProto is the id of the TypeError prototype.
	TypeErrorProto value.Id
	// RangeErrorProto is the id of the RangeError prototype.
	RangeErrorProto value.Id
	// SymbolProto is the id of the symbol prototype.
	SymbolProto value.Id
	// DateProto is the id of the Date prototype.
	DateProto value.Id
	// AsyncGenProto is the id of the async generator prototype.
	AsyncGenProto value.Id
	// AsyncFromSyncProto is the id of the prototype of async-from-sync iterators.
	AsyncFromSyncProto value.Id
	// AsyncIterProto is the id of the prototype async iterators inherit.
	AsyncIterProto value.Id
	// URLProto is the URL prototype, whose built-in accessors have setters;
	// NoObject when the realm has none.
	URLProto value.Id
	// PromiseThen is the intrinsic Promise.prototype.then, which a thenable
	// promise is adopted through directly; NoObject when not installed.
	PromiseThen value.Id
	// AsyncGenFunctionProto is the async generator function prototype, made by
	// SetupAsyncIteration; NoObject before.
	AsyncGenFunctionProto value.Id
	// AsyncFunctionProto is the async function prototype, made by
	// SetupAsyncIteration; NoObject before.
	AsyncFunctionProto value.Id
	// GeneratorFunctionProto is the generator function prototype, linked by
	// SetupAsyncIteration when it and GeneratorProto are both installed;
	// NoObject when absent.
	GeneratorFunctionProto value.Id
	// GeneratorProto is the generator prototype, linked by SetupAsyncIteration
	// when it and GeneratorFunctionProto are both installed; NoObject when
	// absent.
	GeneratorProto value.Id
}
