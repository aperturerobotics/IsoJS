package vmcore

import (
	"github.com/aperturerobotics/isojs/value"
)

// Realm holds the ids of the intrinsic prototypes.
type Realm struct {
	ObjectProto, ArrayProto, FunctionProto, PromiseProto     value.Id
	ErrorProto, TypeErrorProto, RangeErrorProto, SymbolProto value.Id
	DateProto, AsyncGenProto, AsyncFromSyncProto             value.Id
	AsyncIterProto                                           value.Id
	// URLProto is the URL prototype, whose built-in accessors have setters;
	// NoObject when the realm has none.
	URLProto value.Id
	// PromiseThen is the intrinsic Promise.prototype.then, which a thenable
	// promise is adopted through directly; NoObject when not installed.
	PromiseThen value.Id
	// AsyncGenFunctionProto and AsyncFunctionProto are made by
	// SetupAsyncIteration; NoObject before.
	AsyncGenFunctionProto, AsyncFunctionProto value.Id
	// GeneratorFunctionProto and GeneratorProto, when both are installed,
	// are linked by SetupAsyncIteration; NoObject when absent.
	GeneratorFunctionProto, GeneratorProto value.Id
}
