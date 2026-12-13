package gpu

import (
	"fmt"
)

// Obj wraps a WebGPU descriptor dictionary where null fields are treated as absent.
type Obj struct {
	fields map[string]Arg
}

// Get returns the non-null value for key k, or nil if absent or null.
func (o Obj) Get(k string) *Arg {
	if v, ok := o.fields[k]; ok && v.Kind != ArgNull {
		return &v
	}
	return nil
}

// Has reports whether key k is present and non-null.
func (o Obj) Has(k string) bool {
	return o.Get(k) != nil
}

// U32 reads a uint32 field or returns def when absent.
func (o Obj) U32(k string, def uint32) (uint32, error) {
	if v := o.Get(k); v != nil {
		return U32Of(v, k)
	}
	return def, nil
}

// U64 reads a uint64 field (up to MAX_SAFE_INTEGER) or returns def when absent.
func (o Obj) U64(k string, def uint64) (uint64, error) {
	if v := o.Get(k); v != nil {
		return U64Of(v, k)
	}
	return def, nil
}

// OptU32 reads an optional uint32 field.
func (o Obj) OptU32(k string) (*uint32, error) {
	// Return nil if absent, otherwise parse as uint32.
	v := o.Get(k)
	if v == nil {
		return nil, nil
	}
	n, err := U32Of(v, k)
	if err != nil {
		return nil, err
	}
	return &n, nil
}

// F64 reads a float64 field or returns def when absent.
func (o Obj) F64(k string, def float64) (float64, error) {
	if v := o.Get(k); v != nil {
		return Num(v, k)
	}
	return def, nil
}

// Bool reads a boolean field or returns def when absent.
func (o Obj) Bool(k string, def bool) (bool, error) {
	// Return default if absent, otherwise validate boolean kind.
	v := o.Get(k)
	if v == nil {
		return def, nil
	}
	if v.Kind == ArgBool {
		return v.B, nil
	}
	return false, failMsg(fmt.Sprintf("%s must be true or false", k))
}

// ObjField reads an optional nested object field.
func (o Obj) ObjField(k string) (*Obj, error) {
	// Return nil if absent, otherwise parse nested dictionary.
	v := o.Get(k)
	if v == nil {
		return nil, nil
	}
	sub, err := Of(v, k)
	if err != nil {
		return nil, err
	}
	return &sub, nil
}

// List reads a list field (returning nil if absent or null).
func (o Obj) List(k string) ([]Arg, error) {
	return ListOf(o.Get(k), k)
}

// Str reads an optional string field.
func (o Obj) Str(k string) (string, bool, error) {
	v := o.Get(k)
	if v == nil {
		return "", false, nil
	}
	if v.Kind == ArgStr {
		return v.S, true, nil
	}
	return "", false, failMsg(fmt.Sprintf("%s must be a string", k))
}
