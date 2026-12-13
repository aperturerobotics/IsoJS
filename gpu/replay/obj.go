package replay

import (
	"fmt"
)

// Obj wraps a map-typed Arg with typed descriptor field accessors.
type Obj struct {
	fields map[string]Arg
}

// Get returns a pointer to the field value, or nil if absent.
func (o Obj) Get(key string) *Arg {
	v, ok := o.fields[key]
	if !ok {
		return nil
	}
	return &v
}

// Has reports whether key exists in o.
func (o Obj) Has(key string) bool {
	_, ok := o.fields[key]
	return ok
}

// List returns a list field (empty slice if absent or null).
func (o Obj) List(key string) ([]Arg, error) {
	a := o.Get(key)
	if a == nil || a.Kind == ArgNull {
		return nil, nil
	}
	if a.Kind != ArgList {
		return nil, failMsg(fmt.Sprintf("%s must be a list", key))
	}
	return a.List, nil
}

// Obj returns an optional nested object field.
func (o Obj) Obj(key string) (*Obj, error) {
	// Read the field as an optional object, returning nil when it is absent or
	// null.
	a := o.Get(key)
	if a == nil || a.Kind == ArgNull {
		return nil, nil
	}
	sub, err := objOf(a, key)
	if err != nil {
		return nil, err
	}
	return &sub, nil
}

// Str returns an optional string field.
func (o Obj) Str(key string) (string, bool, error) {
	a := o.Get(key)
	if a == nil || a.Kind == ArgNull {
		return "", false, nil
	}
	if a.Kind != ArgStr {
		return "", false, failMsg(fmt.Sprintf("%s must be a string", key))
	}
	return a.Str, true, nil
}

// Bool returns a boolean field or def when absent.
func (o Obj) Bool(key string, def bool) (bool, error) {
	a := o.Get(key)
	if a == nil || a.Kind == ArgNull {
		return def, nil
	}
	if a.Kind != ArgBool {
		return false, failMsg(fmt.Sprintf("%s must be a boolean", key))
	}
	return a.Bool, nil
}

// U32 returns a uint32 field or def when absent.
func (o Obj) U32(key string, def uint32) (uint32, error) {
	a := o.Get(key)
	if a == nil || a.Kind == ArgNull {
		return def, nil
	}
	return u32Of(a, key)
}

// U64 returns a uint64 field or def when absent.
func (o Obj) U64(key string, def uint64) (uint64, error) {
	a := o.Get(key)
	if a == nil || a.Kind == ArgNull {
		return def, nil
	}
	return u64Of(a, key)
}

// F64 returns a float64 field or def when absent.
func (o Obj) F64(key string, def float64) (float64, error) {
	a := o.Get(key)
	if a == nil || a.Kind == ArgNull {
		return def, nil
	}
	return numOf(a, key)
}
