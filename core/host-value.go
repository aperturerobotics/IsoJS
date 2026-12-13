package core

import "fmt"

// HostValue represents a value crossing the boundary between a script and its host.
//
// Kind selects which of the remaining fields is meaningful. A KindFunction value
// carries either Func (a guarded, possibly asynchronous HostFunction) or CallFn
// (a plain synchronous HostFunc).
type HostValue struct {
	// Kind selects which of the other fields holds the value.
	Kind ValueKind
	// Bool is the value of a KindBool value.
	Bool bool
	// Number is the value of a KindNumber value.
	Number float64
	// Str is the value of a KindString value.
	Str string
	// Bytes is the value of a KindBytes value.
	Bytes []byte
	// Array holds the elements of a KindArray value.
	Array []HostValue
	// Object holds the ordered fields of a KindObject value.
	Object []HostField
	// Func is the guarded, possibly asynchronous host function of a KindFunction
	// value.
	Func *HostFunction
	// CallFn is the plain synchronous host function of a KindFunction value.
	CallFn HostFunc
	// DirectFunc is the host function of a KindDirectFunction value, which runs on
	// the evaluation context.
	DirectFunc DirectHostFunc
	// MarkerID identifies the script function a KindMarkedFunction value stands
	// for.
	MarkerID uint64
	// SecretID identifies the secret a KindSecretHandle value refers to.
	SecretID uint64
	// Response is the response of a KindResponse value.
	Response *StreamingResponse
	// ErrKind is the error name of a KindError value.
	ErrKind string
	// ErrMsg is the error message of a KindError value.
	ErrMsg string
	// Located reports whether a KindError value takes its location from the call
	// site.
	Located bool
}

// Field looks up the last occurrence of key in an object HostValue.
// Matching JavaScript object semantics, later fields with the same key override earlier ones.
func (v HostValue) Field(key string) (HostValue, bool) {
	if v.Kind != KindObject {
		return Undefined(), false
	}
	for i := len(v.Object) - 1; i >= 0; i-- {
		if v.Object[i].Key == key {
			return v.Object[i].Value, true
		}
	}
	return Undefined(), false
}

// AsStr returns the string payload when v is a KindString value.
func (v HostValue) AsStr() (string, bool) {
	if v.Kind != KindString {
		return "", false
	}
	return v.Str, true
}

// Get is an alias of Field.
func (v HostValue) Get(key string) (HostValue, bool) { return v.Field(key) }

// Call invokes a KindFunction value, whichever host function form backs it.
func (v HostValue) Call(args []HostValue, call *CallContext) (HostValue, error) {
	switch {
	case v.Kind != KindFunction:
		return Undefined(), fmt.Errorf("value of kind %d is not callable", v.Kind)
	case v.CallFn != nil:
		return v.CallFn(args, call)
	case v.Func != nil:
		return v.Func.CallAwait(args...)
	default:
		return Undefined(), fmt.Errorf("function value has no implementation")
	}
}

// Clone returns a deep copy of the HostValue so runs cannot mutate shared input state.
func (v HostValue) Clone() HostValue {
	switch v.Kind {
	case KindBytes:
		return BytesValue(v.Bytes)
	case KindArray:
		out := make([]HostValue, len(v.Array))
		for i, item := range v.Array {
			out[i] = item.Clone()
		}
		return ArrayValue(out)
	case KindObject:
		out := make([]HostField, len(v.Object))
		for i, f := range v.Object {
			out[i] = HostField{Key: f.Key, Value: f.Value.Clone()}
		}
		return ObjectValue(out...)
	default:
		return v
	}
}
