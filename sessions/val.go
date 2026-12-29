// Package sessions provides durable and live JavaScript sessions backed by
// isojs/engine and isojs/vm.
package sessions

import "github.com/aperturerobotics/isojs/vm"

// Val represents a VM value scoped to a direct host function or session call.
type Val struct {
	// v is the underlying vm.Value.
	v vm.Value
}

// ValOf wraps a vm.Value, normalizing uninitialized slots to undefined.
func ValOf(v vm.Value) Val {
	if v.Kind == vm.KindUninit {
		v = vm.UndefValue()
	}
	return Val{v: v}
}

// Undefined returns the JavaScript undefined value.
func Undefined() Val { return ValOf(vm.UndefValue()) }

// Null returns the JavaScript null value.
func Null() Val { return ValOf(vm.NullValue()) }

// Bool returns a JavaScript boolean value.
func Bool(b bool) Val { return ValOf(vm.BoolValue(b)) }

// Num returns a JavaScript number value.
func Num(n float64) Val { return ValOf(vm.NumValue(n)) }

// Raw returns the underlying vm.Value.
func (v Val) Raw() vm.Value { return v.v }

// IsUndefined reports whether v is JavaScript undefined.
func (v Val) IsUndefined() bool { return v.v.Kind == vm.KindUndef }

// IsNull reports whether v is JavaScript null.
func (v Val) IsNull() bool { return v.v.Kind == vm.KindNull }

// AsBool extracts the boolean value if v is a boolean.
func (v Val) AsBool() (bool, bool) {
	if v.v.Kind == vm.KindBool {
		return v.v.Bool, true
	}
	return false, false
}

// AsFloat64 extracts the float64 value if v is a number.
func (v Val) AsFloat64() (float64, bool) {
	if v.v.Kind == vm.KindNum {
		return v.v.Num, true
	}
	return 0, false
}
