package strbuiltin

import (
	"math/big"
)

// Value is a dynamically typed ECMAScript value.
type Value struct {
	Kind ValueKind
	Bool bool
	Num  float64
	Str  string
	Big  *big.Int
	Sym  *Symbol
	Obj  ObjID
}

// IsNullish reports whether v is undefined or null.
func (v Value) IsNullish() bool {
	return v.Kind == KindUndef || v.Kind == KindUninit || v.Kind == KindNull
}

// IsUndefined reports whether v is undefined.
func (v Value) IsUndefined() bool { return v.Kind == KindUndef || v.Kind == KindUninit }
