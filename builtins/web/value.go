package web

import (
	"math"
)

// Value represents a dynamically typed runtime value.
type Value struct {
	Kind ValueKind
	Bool bool
	Num  float64
	Str  string
	Obj  ObjID
}

// IsNullish reports whether v is undefined or null.
func (v Value) IsNullish() bool {
	return v.Kind == ValUndef || v.Kind == ValNull
}

// IsTruthy reports the boolean coercion of v.
func (v Value) IsTruthy() bool {
	switch v.Kind {
	case ValUndef, ValUninit, ValNull:
		return false
	case ValBool:
		return v.Bool
	case ValNum:
		return v.Num != 0 && !math.IsNaN(v.Num)
	case ValStr:
		return len(v.Str) > 0
	default:
		return true
	}
}

// AsObj returns the object ID if v is an object value.
func (v Value) AsObj() (ObjID, bool) {
	if v.Kind == ValObj {
		return v.Obj, true
	}
	return 0, false
}
