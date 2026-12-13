package vm

import (
	"math/big"
)

// Obj represents a heap-allocated object in the VM.
type Obj struct {
	// Proto is the prototype object's id, or NoID.
	Proto Id
	// Shape identifies the property layout for inline caches; zero means none is assigned.
	Shape uint32
	// Kind selects which payload the object carries.
	Kind ObjKind
	// Contained reports that the object was stored as an array element or data property.
	Contained bool
	// Props is the object's own properties.
	Props PropTable

	// Items holds the elements of an array.
	Items []Value
	// Closure is the payload of an ObjClosure.
	Closure *ClosureData
	// Native is the payload of an ObjNative.
	Native *NativeData
	// Bound is the payload of an ObjBound.
	Bound *BoundData
	// Failure is the failure record of an ObjError.
	Failure *Failure
	// Gen is the state of an ObjGenerator.
	Gen *GenState
	// AsyncGen is the state of an ObjAsyncGenerator.
	AsyncGen *AsyncGenState
	// Promise is the payload of an ObjPromise.
	Promise *PromiseData
	// BigInt is the value of an ObjBigInt.
	BigInt *big.Int
	// Ns is the module path of an ObjNamespace.
	Ns *NsPath

	// Flags holds host-level object flags such as FlagOpaque.
	Flags ObjFlags

	// Table is the entries of an ObjMap or ObjSet (see api.go).
	Table *OrderedMap
	// MapIter is the cursor of an ObjMapIter.
	MapIter *MapIterData
	// Storage is the raw bytes of an ObjStorage.
	Storage []byte
	// Bytes describes the view of an ObjBytes.
	Bytes *BytesView
	// Decoder is the options of an ObjDecoder.
	Decoder *DecoderData
	// Exotic is the cursor of an ObjExoticIter.
	Exotic *ExoticIterData
	// Data holds a payload owned by a host built-in package, such as the
	// state of an ObjIterHelper.
	Data any
}

// NewObj constructs an Obj with the given prototype and kind.
func NewObj(proto Id, kind ObjKind) Obj {
	return Obj{Proto: proto, Kind: kind}
}
