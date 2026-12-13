package strbuiltin

import (
	"math/big"
)

// Value is a dynamically typed ECMAScript value.
type Value struct {
	// Kind is the kind that selects which of the other fields holds the value.
	Kind ValueKind
	// Bool is the value of a boolean.
	Bool bool
	// Num is the value of a number.
	Num float64
	// Str is the text of a string, in WTF-8.
	Str string
	// Big is the value of a BigInt.
	Big *big.Int
	// Sym is the symbol of a symbol value.
	Sym *Symbol
	// Obj is the object a reference value points to.
	Obj ObjID
}

// IsNullish reports whether v is undefined or null.
func (v Value) IsNullish() bool {
	return v.Kind == KindUndef || v.Kind == KindUninit || v.Kind == KindNull
}

// IsUndefined reports whether v is undefined.
func (v Value) IsUndefined() bool { return v.Kind == KindUndef || v.Kind == KindUninit }
