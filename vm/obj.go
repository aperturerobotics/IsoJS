package vm

import (
	"math/big"
)

// Obj represents a heap-allocated object in the VM.
type Obj struct {
	Proto     Id
	Shape     uint32
	Kind      ObjKind
	Contained bool
	Props     PropTable

	// Kind-specific payloads.
	Items    []Value
	Closure  *ClosureData
	Native   *NativeData
	Bound    *BoundData
	Failure  *Failure
	Gen      *GenState
	AsyncGen *AsyncGenState
	Promise  *PromiseData
	BigInt   *big.Int
	Ns       *NsPath

	// Flags holds host-level object flags such as FlagOpaque.
	Flags ObjFlags

	// Host built-in payloads (see api.go).
	Table   *OrderedMap     // ObjMap, ObjSet
	MapIter *MapIterData    // ObjMapIter
	HostGen *GeneratorData  // ObjGenerator driven by a host step function
	Storage []byte          // ObjStorage
	Bytes   *BytesView      // ObjBytes
	Decoder *DecoderData    // ObjDecoder
	Exotic  *ExoticIterData // ObjExoticIter
	// Data holds a payload owned by a host built-in package, such as the
	// state of an ObjIterHelper.
	Data any
}

// NewObj constructs an Obj with the given prototype and kind.
func NewObj(proto Id, kind ObjKind) Obj {
	return Obj{Proto: proto, Kind: kind}
}
