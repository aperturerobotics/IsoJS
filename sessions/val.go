package sessions

// Val represents a VM value scoped to a direct host function or LiveSession.Enter call.
type Val struct {
	v Value
}

// IsUndefined reports whether v is JavaScript undefined.
func (v Val) IsUndefined() bool { return v.v.Kind == KindUndef }

// IsNull reports whether v is JavaScript null.
func (v Val) IsNull() bool { return v.v.Kind == KindNull }

// AsBool extracts the boolean value if v is a boolean.
func (v Val) AsBool() (bool, bool) {
	if v.v.Kind == KindBool {
		return v.v.Bool, true
	}
	return false, false
}

// AsFloat64 extracts the float64 value if v is a number.
func (v Val) AsFloat64() (float64, bool) {
	if v.v.Kind == KindNum {
		return v.v.Num, true
	}
	return 0, false
}
