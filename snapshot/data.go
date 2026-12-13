package snapshot

import (
	"math"
)

// Data represents plain JSON-like structured data that may contain unpaired UTF-16 strings.
type Data struct {
	// Kind selects which of the remaining fields is populated.
	Kind DataKind
	// Bool is the value when Kind is DataBool.
	Bool bool
	// Num is the value when Kind is DataNumber.
	Num float64
	// Str is the value when Kind is DataString.
	Str HostString
	// Array holds the elements when Kind is DataArray.
	Array []Data
	// Object holds the fields when Kind is DataObject.
	Object []DataField
}

// ToHost converts a scalar Data value to its corresponding HostValue.
func (d Data) ToHost() HostValue {
	switch d.Kind {
	case DataNull:
		return HostNull()
	case DataBool:
		return HostBool(d.Bool)
	case DataNumber:
		return HostNumber(d.Num)
	case DataString:
		return HostValue{Kind: HostValString, Str: d.Str}
	case DataFunctionMarker:
		return HostValue{Kind: HostValFunctionMarker}
	default:
		return HostNull()
	}
}

// ToJSON converts shallow well-formed Data into a plain JSON-compatible Go value.
func (d Data) ToJSON() any {
	switch d.Kind {
	case DataNull:
		return nil
	case DataBool:
		return d.Bool
	case DataNumber:
		if math.IsNaN(d.Num) || math.IsInf(d.Num, 0) {
			return nil
		}
		return d.Num
	case DataString:
		return d.Str.String()
	case DataArray:
		out := make([]any, len(d.Array))
		for i, item := range d.Array {
			out[i] = item.ToJSON()
		}
		return out
	case DataObject:
		out := make(map[string]any, len(d.Object))
		for _, f := range d.Object {
			out[f.Key.String()] = f.Val.ToJSON()
		}
		return out
	default:
		return nil
	}
}
