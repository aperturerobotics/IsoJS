package gpu

import (
	"encoding/json"
	"fmt"
)

// ArgKind tags the dynamic value carried by a WebGPU batch op argument.
type ArgKind uint8

const (
	ArgNull ArgKind = iota
	ArgBool
	ArgNum
	ArgStr
	ArgList
	ArgMap
)

// Arg represents a dynamically typed argument inside a WebGPU replay batch.
type Arg struct {
	Kind ArgKind
	B    bool
	N    float64
	S    string
	L    []Arg
	M    map[string]Arg
}

// Batch holds the decoded ops and binary payload of a posted GPU batch.
type Batch struct {
	Ops   []Arg
	Bytes []byte
}

// FromJSON parses a JSON value into an Arg tree.
func FromJSON(raw []byte) (Arg, error) {
	// Decode generic JSON value and convert recursively into Arg.
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return Arg{}, err
	}
	return fromAny(v)
}

func fromAny(v any) (Arg, error) {
	switch x := v.(type) {
	case nil:
		return Arg{Kind: ArgNull}, nil
	case bool:
		return Arg{Kind: ArgBool, B: x}, nil
	case float64:
		return Arg{Kind: ArgNum, N: x}, nil
	case string:
		return Arg{Kind: ArgStr, S: x}, nil
	case []any:
		list := make([]Arg, len(x))
		for i, item := range x {
			a, err := fromAny(item)
			if err != nil {
				return Arg{}, err
			}
			list[i] = a
		}
		return Arg{Kind: ArgList, L: list}, nil
	case map[string]any:
		m := make(map[string]Arg, len(x))
		for k, item := range x {
			a, err := fromAny(item)
			if err != nil {
				return Arg{}, err
			}
			m[k] = a
		}
		return Arg{Kind: ArgMap, M: m}, nil
	default:
		return Arg{}, fmt.Errorf("unsupported JSON value %T", v)
	}
}

// Has reports whether a map Arg contains key.
func (a Arg) Has(key string) bool {
	if a.Kind != ArgMap {
		return false
	}
	_, ok := a.M[key]
	return ok
}

// Get returns the value for key in a map Arg.
func (a Arg) Get(key string) (Arg, bool) {
	if a.Kind != ArgMap {
		return Arg{}, false
	}
	v, ok := a.M[key]
	return v, ok
}

// Bool returns the boolean payload if a is ArgBool.
func (a Arg) Bool() (bool, bool) {
	if a.Kind != ArgBool {
		return false, false
	}
	return a.B, true
}

// F64 returns the float64 payload if a is ArgNum.
func (a Arg) F64() (float64, bool) {
	if a.Kind != ArgNum {
		return 0, false
	}
	return a.N, true
}

// List returns the slice payload if a is ArgList.
func (a Arg) List() ([]Arg, bool) {
	if a.Kind != ArgList {
		return nil, false
	}
	return a.L, true
}

// Enumeration returns the string payload if a is ArgStr and matches one of allowed.
func (a Arg) Enumeration(allowed ...string) (string, bool) {
	// Verify string kind and membership in allowed enum values.
	if a.Kind != ArgStr {
		return "", false
	}
	for _, s := range allowed {
		if a.S == s {
			return a.S, true
		}
	}
	return "", false
}
