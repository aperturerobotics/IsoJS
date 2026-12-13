package hostfunc

import (
	"math"
	"strconv"
)

// HostValue is a value on the host side of the runtime boundary.
// The zero value represents undefined.
type HostValue struct {
	// Kind selects which of the payload fields is meaningful.
	Kind HostValueKind
	// BoolVal is the payload of a boolean.
	BoolVal bool
	// NumVal is the payload of a number.
	NumVal float64
	// StrVal is the payload of a string.
	StrVal HostString
	// ArrayVal is the payload of an array.
	ArrayVal []*HostValue // nil entry denotes a sparse hole
	// ObjectVal is the payload of an object.
	ObjectVal []HostProperty
	// MapVal is the payload of a Map.
	MapVal []HostEntry
	// SetVal is the payload of a Set.
	SetVal []HostValue
	// FuncVal is the payload of a function.
	FuncVal *HostFunction
	// DurableVal is the payload of a durable function.
	DurableVal *DurableFunction
	// NamespaceVal is the payload of a namespace.
	NamespaceVal *Namespace
	// ErrVal is the payload of an error.
	ErrVal *HostError
	// FailureVal is the payload of a failure.
	FailureVal *Failure
	// RegExpFlags is the flag text of a RegExp, whose source is held in StrVal.
	RegExpFlags string
	// URLVal is the text of a URL.
	URLVal string
	// PairsVal is the payload of URLSearchParams and Headers.
	PairsVal []NameValue
	// BytesVal is the payload of a byte buffer.
	BytesVal []byte
	// TypedVal is the payload of a typed array.
	TypedVal *TypedArray
	// ResponseVal is the payload of a streaming response.
	ResponseVal *StreamingResponse
}

// Get returns the value of key when v is an object containing that key.
func (v HostValue) Get(key string) (HostValue, bool) {
	if v.Kind != HostObject {
		return UndefinedValue(), false
	}
	for _, prop := range v.ObjectVal {
		if prop.Key.EqualStr(key) {
			return prop.Value, true
		}
	}
	return UndefinedValue(), false
}

// AsStr returns the well-formed UTF-8 string when v is a string value.
func (v HostValue) AsStr() (string, bool) {
	if v.Kind != HostKindString {
		return "", false
	}
	return v.StrVal.AsStr()
}

// AsHostString returns the HostString when v is a string value.
func (v HostValue) AsHostString() (HostString, bool) {
	if v.Kind != HostKindString {
		return HostString{}, false
	}
	return v.StrVal, true
}

// AsFloat64 returns the float64 value when v is a number.
func (v HostValue) AsFloat64() (float64, bool) {
	if v.Kind != HostNumber {
		return 0, false
	}
	return v.NumVal, true
}

// ToJSON converts v to a JSON-compatible Go value following JSON.stringify rules:
// undefined, functions, namespaces, markers, and interrupts return (nil, false).
func (v HostValue) ToJSON() (any, bool) {
	switch v.Kind {
	case HostArray:
		out := make([]any, len(v.ArrayVal))
		for i, item := range v.ArrayVal {
			if item == nil {
				out[i] = nil
				continue
			}
			if j, ok := item.ToJSON(); ok {
				out[i] = j
			}
		}
		return out, true
	case HostSet:
		out := make([]any, len(v.SetVal))
		for i, item := range v.SetVal {
			if j, ok := item.ToJSON(); ok {
				out[i] = j
			}
		}
		return out, true
	case HostObject:
		out := make(map[string]any, len(v.ObjectVal))
		for _, prop := range v.ObjectVal {
			if j, ok := prop.Value.ToJSON(); ok {
				out[prop.Key.ToStringLossy()] = j
			}
		}
		return out, true
	default:
		return v.leafJSON()
	}
}

func (v HostValue) leafJSON() (any, bool) {
	switch v.Kind {
	case HostUndefined, HostKindFunction, HostKindDurable, HostKindNamespace, HostFunctionMarker, HostInterrupt:
		return nil, false
	case HostNull:
		return nil, true
	case HostBool:
		return v.BoolVal, true
	case HostNumber:
		if math.IsNaN(v.NumVal) || math.IsInf(v.NumVal, 0) {
			return nil, true
		}
		if math.Trunc(v.NumVal) == v.NumVal && math.Abs(v.NumVal) < maxSafeJSONInt {
			return int64(v.NumVal), true
		}
		return v.NumVal, true
	case HostKindString:
		return v.StrVal.ToStringLossy(), true
	case HostMap, HostRegExp, HostSearchParams, HostHeaders:
		return map[string]any{}, true
	case HostResponse:
		redirected := false
		if v.ResponseVal != nil {
			redirected = v.ResponseVal.Redirected
		}
		return map[string]any{"response": map[string]any{}, "redirected": redirected}, true
	case HostDate:
		if !IsValidTime(v.NumVal) {
			return nil, true
		}
		return FormatISOString(v.NumVal), true
	case HostURL:
		return v.URLVal, true
	case HostBytes:
		out := make(map[string]any, len(v.BytesVal))
		for i, b := range v.BytesVal {
			out[strconv.Itoa(i)] = int64(b)
		}
		return out, true
	case HostBuffer:
		data := make([]any, len(v.BytesVal))
		for i, b := range v.BytesVal {
			data[i] = int64(b)
		}
		return map[string]any{"type": "Buffer", "data": data}, true
	case HostKindTypedArray:
		if v.TypedVal == nil || v.TypedVal.Kind() == TypedKindArrayBuffer || v.TypedVal.Kind() == TypedKindDataView {
			return map[string]any{}, true
		}
		vals := v.TypedVal.Values()
		out := make(map[string]any, len(vals))
		for i, elem := range vals {
			if math.IsNaN(elem) || math.IsInf(elem, 0) {
				out[strconv.Itoa(i)] = nil
			} else {
				out[strconv.Itoa(i)] = elem
			}
		}
		return out, true
	case HostKindError, HostKindLocated:
		if v.ErrVal == nil {
			return map[string]any{"name": "", "message": ""}, true
		}
		return map[string]any{
			"name":    v.ErrVal.Name.ToStringLossy(),
			"message": v.ErrVal.Message.ToStringLossy(),
		}, true
	case HostKindFailure:
		if v.FailureVal == nil {
			return map[string]any{"kind": "", "message": "", "suggestions": []any{}}, true
		}
		sug := make([]any, len(v.FailureVal.Suggestions))
		for i, s := range v.FailureVal.Suggestions {
			sug[i] = s.ToStringLossy()
		}
		return map[string]any{
			"kind":        v.FailureVal.Kind,
			"message":     v.FailureVal.Message.ToStringLossy(),
			"suggestions": sug,
		}, true
	default:
		return nil, false
	}
}
