package host

import (
	"math/big"
)

// HostValue is a value exchanged with host functions, copied out of the VM.
type HostValue struct {
	Kind HostValueKind
	Bool bool
	Num  float64
	Str  HostString
	Big  *big.Int
	// Items holds an array's or a Set's items.
	Items []HostValue
	// Entries holds an object's fields, an error's own fields, or a function's
	// own properties.
	Entries []HostEntry
	// Pairs holds a Map's entries.
	Pairs []HostPair
	Bytes []byte
	// ErrName and Str carry a HostError's name and message; Cause its cause.
	ErrName string
	Cause   *HostValue
	// Func, Durable and Namespace carry the payload of their kinds.
	Func      *HostFunction
	Durable   *DurableFunction
	Namespace *Namespace
}
