package host

import (
	"math/big"
)

// HostValue is a value exchanged with host functions, copied out of the VM.
type HostValue struct {
	// Kind selects which of the remaining fields is populated.
	Kind HostValueKind
	// Bool is the value of a HostBool.
	Bool bool
	// Num is the value of a HostNumber.
	Num float64
	// Str is the content of a HostText.
	Str HostString
	// Big is the value of a HostBigInt.
	Big *big.Int
	// Items holds an array's or a Set's items.
	Items []HostValue
	// Entries holds an object's fields, an error's own fields, or a function's
	// own properties.
	Entries []HostEntry
	// Pairs holds a Map's entries.
	Pairs []HostPair
	// Bytes is the content of a HostBytes.
	Bytes []byte
	// ErrName and Str carry a HostError's name and message; Cause its cause.
	ErrName string
	// Cause is the cause of a HostError.
	Cause *HostValue
	// Func is the host function of a HostFunc.
	Func *HostFunction
	// Durable is the durable function of a HostDurable.
	Durable *DurableFunction
	// Namespace is the namespace of a HostNamespace.
	Namespace *Namespace
}
