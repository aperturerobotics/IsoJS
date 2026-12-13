// Package foundation provides core runtime building blocks: data values,
// diagnostics, nesting checks, providers, time utilities, and host strings.
package foundation

import (
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"
)

// DataKind identifies the variant held by a Data value.
type DataKind uint8

const (
	// DataNull represents JSON null.
	DataNull DataKind = iota
	// DataBool represents a JSON boolean.
	DataBool
	// DataNumber represents a JSON number.
	DataNumber
	// DataString represents a string that may contain unpaired UTF-16 surrogates.
	DataString
	// DataArray represents an ordered sequence of Data values.
	DataArray
	// DataObject represents an ordered sequence of key-value fields.
	DataObject
	// DataFunctionMarker marks a function value in a run result; omitted in object
	// JSON serialization and written as null at top level or in arrays.
	DataFunctionMarker
)

// Field is an ordered key-value pair in a DataObject.
type Field struct {
	Key   HostString
	Value Data
}

// Data represents JSON data as produced by a program, preserving object key order
// and unpaired UTF-16 surrogates in strings and keys.
type Data struct {
	Kind   DataKind
	Bool   bool
	Number json.Number
	Str    HostString
	Array  []Data
	Object []Field
}

// copyLevels is the maximum recursive depth used by Copy before switching to an explicit stack.
const copyLevels = 64

// NullData returns a DataNull value.
func NullData() Data {
	return Data{Kind: DataNull}
}

// BoolData returns a DataBool value.
func BoolData(b bool) Data {
	return Data{Kind: DataBool, Bool: b}
}

// NumberData returns a DataNumber value from a json.Number.
func NumberData(n json.Number) Data {
	return Data{Kind: DataNumber, Number: n}
}

// IntData returns a DataNumber value from an int64.
func IntData(n int64) Data {
	return Data{Kind: DataNumber, Number: json.Number(strconv.FormatInt(n, 10))}
}

// FloatData returns a DataNumber for finite floats, or DataNull for NaN/Inf.
func FloatData(f float64) Data {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return NullData()
	}
	return Data{Kind: DataNumber, Number: json.Number(strconv.FormatFloat(f, 'g', -1, 64))}
}

// StringData returns a DataString value from a HostString.
func StringData(s HostString) Data {
	return Data{Kind: DataString, Str: s}
}

// TextData returns a DataString value from a UTF-8 Go string.
func TextData(s string) Data {
	return Data{Kind: DataString, Str: NewHostString(s)}
}

// ArrayData returns a DataArray value.
func ArrayData(items []Data) Data {
	return Data{Kind: DataArray, Array: items}
}

// ObjectData returns a DataObject value.
func ObjectData(fields []Field) Data {
	return Data{Kind: DataObject, Object: fields}
}

// FunctionMarkerData returns a DataFunctionMarker value.
func FunctionMarkerData() Data {
	return Data{Kind: DataFunctionMarker}
}

// IsNull reports whether d is DataNull.
func (d Data) IsNull() bool {
	return d.Kind == DataNull
}

// AsString returns the HostString and true when d is DataString.
func (d Data) AsString() (HostString, bool) {
	if d.Kind == DataString {
		return d.Str, true
	}
	return HostString{}, false
}

// Get returns the value for key and true when d is DataObject and contains key.
func (d Data) Get(key string) (Data, bool) {
	// Linear scan preserves exact key order matching the program's object.
	if d.Kind != DataObject {
		return Data{}, false
	}
	for _, f := range d.Object {
		if f.Key.EqualString(key) {
			return f.Value, true
		}
	}
	return Data{}, false
}

// ToJSON converts d into standard Go JSON values (nil, bool, json.Number, string,
// []any, map[string]any), replacing unpaired surrogates with U+FFFD and omitting
// DataFunctionMarker object fields.
func (d Data) ToJSON() any {
	// Dispatch by DataKind; FunctionMarker maps to nil at top level and in arrays.
	switch d.Kind {
	case DataNull, DataFunctionMarker:
		return nil
	case DataBool:
		return d.Bool
	case DataNumber:
		return d.Number
	case DataString:
		return d.Str.ToStringLossy()
	case DataArray:
		out := make([]any, len(d.Array))
		for i, item := range d.Array {
			out[i] = item.ToJSON()
		}
		return out
	case DataObject:
		out := make(map[string]any, len(d.Object))
		for _, f := range d.Object {
			if f.Value.Kind != DataFunctionMarker {
				out[f.Key.ToStringLossy()] = f.Value.ToJSON()
			}
		}
		return out
	default:
		return nil
	}
}

// FromJSON converts a Go JSON value (nil, bool, numeric types, string, []any,
// map[string]any) into a Data value. Map keys are sorted for deterministic order.
func FromJSON(v any) Data {
	// Convert each standard Go JSON representation into its corresponding Data variant.
	switch val := v.(type) {
	case nil:
		return NullData()
	case bool:
		return BoolData(val)
	case json.Number:
		return NumberData(val)
	case float64:
		return FloatData(val)
	case int:
		return IntData(int64(val))
	case int64:
		return IntData(val)
	case uint64:
		return NumberData(json.Number(strconv.FormatUint(val, 10)))
	case string:
		return TextData(val)
	case []any:
		items := make([]Data, len(val))
		for i, item := range val {
			items[i] = FromJSON(item)
		}
		return ArrayData(items)
	case map[string]any:
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		fields := make([]Field, len(keys))
		for i, k := range keys {
			fields[i] = Field{Key: NewHostString(k), Value: FromJSON(val[k])}
		}
		return ObjectData(fields)
	default:
		return NullData()
	}
}

// ToJSONString serializes d as compact JSON text matching JSON.stringify,
// escaping unpaired UTF-16 surrogates as lowercase \uXXXX sequences.
func (d Data) ToJSONString() string {
	var b strings.Builder
	d.writeJSON(&b)
	return b.String()
}

// String implements fmt.Stringer by returning ToJSONString.
func (d Data) String() string {
	return d.ToJSONString()
}

// MarshalJSON implements json.Marshaler using ToJSONString.
func (d Data) MarshalJSON() ([]byte, error) {
	return []byte(d.ToJSONString()), nil
}

// writeJSON appends the compact JSON serialization of d to b.
func (d Data) writeJSON(b *strings.Builder) {
	// Format scalars directly and recurse over array elements and non-marker object fields.
	switch d.Kind {
	case DataNull, DataFunctionMarker:
		b.WriteString("null")
	case DataBool:
		if d.Bool {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case DataNumber:
		if d.Number == "" {
			b.WriteString("0")
		} else {
			b.WriteString(string(d.Number))
		}
	case DataString:
		writeJSONString(b, d.Str)
	case DataArray:
		b.WriteByte('[')
		for i, item := range d.Array {
			if i > 0 {
				b.WriteByte(',')
			}
			item.writeJSON(b)
		}
		b.WriteByte(']')
	case DataObject:
		b.WriteByte('{')
		first := true
		for _, f := range d.Object {
			if f.Value.Kind == DataFunctionMarker {
				continue
			}
			if !first {
				b.WriteByte(',')
			}
			first = false
			writeJSONString(b, f.Key)
			b.WriteByte(':')
			f.Value.writeJSON(b)
		}
		b.WriteByte('}')
	}
}

// Equal reports whether d and other are structurally identical Data values.
func (d Data) Equal(other Data) bool {
	// Compare kinds first, then compare variant payloads recursively.
	if d.Kind != other.Kind {
		return false
	}
	switch d.Kind {
	case DataNull, DataFunctionMarker:
		return true
	case DataBool:
		return d.Bool == other.Bool
	case DataNumber:
		return d.Number == other.Number
	case DataString:
		return d.Str.Equal(other.Str)
	case DataArray:
		if len(d.Array) != len(other.Array) {
			return false
		}
		for i := range d.Array {
			if !d.Array[i].Equal(other.Array[i]) {
				return false
			}
		}
		return true
	case DataObject:
		if len(d.Object) != len(other.Object) {
			return false
		}
		for i := range d.Object {
			if !d.Object[i].Key.Equal(other.Object[i].Key) || !d.Object[i].Value.Equal(other.Object[i].Value) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

// smallObjectKeyThreshold is the object size up to which EqualJSON checks duplicate keys linearly.
const smallObjectKeyThreshold = 16

// EqualJSON reports whether d is well-formed and equal to the Go JSON value other.
// FunctionMarker values are never equal to any JSON value.
func (d Data) EqualJSON(other any) bool {
	switch d.Kind {
	case DataNull:
		return other == nil
	case DataBool:
		b, ok := other.(bool)
		return ok && d.Bool == b
	case DataNumber:
		return equalJSONNumber(d.Number, other)
	case DataString:
		s, ok := other.(string)
		return ok && d.Str.EqualString(s)
	case DataArray:
		items, ok := other.([]any)
		if !ok || len(d.Array) != len(items) {
			return false
		}
		for i := range d.Array {
			if !d.Array[i].EqualJSON(items[i]) {
				return false
			}
		}
		return true
	case DataObject:
		m, ok := other.(map[string]any)
		if !ok || len(d.Object) != len(m) {
			return false
		}
		return equalJSONObject(d.Object, m)
	default:
		return false
	}
}

// equalJSONNumber reports whether n equals a standard Go JSON numeric value.
func equalJSONNumber(n json.Number, other any) bool {
	switch v := other.(type) {
	case json.Number:
		return n == v
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
		return string(n) == strconv.FormatFloat(v, 'g', -1, 64)
	case int:
		return string(n) == strconv.FormatInt(int64(v), 10)
	case int64:
		return string(n) == strconv.FormatInt(v, 10)
	case uint64:
		return string(n) == strconv.FormatUint(v, 10)
	default:
		return false
	}
}

// equalJSONObject reports whether fields contain unique well-formed UTF-8 keys matching m.
func equalJSONObject(fields []Field, m map[string]any) bool {
	// For small objects, check duplicate keys linearly to avoid map allocation.
	if len(fields) <= smallObjectKeyThreshold {
		for i, f := range fields {
			key, ok := f.Key.AsUTF8()
			if !ok {
				return false
			}
			mv, exists := m[key]
			if !exists || !f.Value.EqualJSON(mv) {
				return false
			}
			for j := range i {
				if fields[j].Key.EqualString(key) {
					return false
				}
			}
		}
		return true
	}

	// For larger objects, track seen keys in a hash set for O(n) verification.
	seen := make(map[string]struct{}, len(fields))
	for _, f := range fields {
		key, ok := f.Key.AsUTF8()
		if !ok {
			return false
		}
		if _, dup := seen[key]; dup {
			return false
		}
		seen[key] = struct{}{}
		mv, exists := m[key]
		if !exists || !f.Value.EqualJSON(mv) {
			return false
		}
	}
	return true
}

// Copy returns a deep copy of d, recursing at most copyLevels deep before
// switching to an explicit heap stack so arbitrarily nested values copy safely.
func (d Data) Copy() Data {
	return d.copyWithin(copyLevels)
}

// copyWithin copies d recursively up to levels deep, delegating deeper subtrees to copyDeep.
func (d Data) copyWithin(levels int) Data {
	// Switch to iterative copying once the recursion budget is exhausted.
	if levels == 0 && (d.Kind == DataArray || d.Kind == DataObject) {
		return d.copyDeep()
	}

	// Copy containers recursively and return scalars by value.
	switch d.Kind {
	case DataArray:
		out := make([]Data, len(d.Array))
		for i, item := range d.Array {
			out[i] = item.copyWithin(levels - 1)
		}
		return ArrayData(out)
	case DataObject:
		out := make([]Field, len(d.Object))
		for i, f := range d.Object {
			out[i] = Field{Key: f.Key, Value: f.Value.copyWithin(levels - 1)}
		}
		return ObjectData(out)
	default:
		return d
	}
}

type copyFrame struct {
	isObject bool
	srcArray []Data
	dstArray []Data
	srcObj   []Field
	dstObj   []Field
	index    int
	pending  HostString
}

// copyDeep performs a deep copy using an explicit stack to handle arbitrary nesting depth.
func (d Data) copyDeep() Data {
	// Maintain a stack of open arrays/objects and attach each finished value to its parent.
	var stack []copyFrame
	next := d
	for {
		var done Data
		hasDone := false
		switch next.Kind {
		case DataArray:
			stack = append(stack, copyFrame{
				srcArray: next.Array,
				dstArray: make([]Data, 0, len(next.Array)),
			})
		case DataObject:
			stack = append(stack, copyFrame{
				isObject: true,
				srcObj:   next.Object,
				dstObj:   make([]Field, 0, len(next.Object)),
			})
		default:
			done = next
			hasDone = true
		}

		// Drain completed values upward until the next child needs visiting or the root finishes.
		for {
			if len(stack) == 0 {
				return done
			}
			top := &stack[len(stack)-1]
			if !top.isObject {
				if hasDone {
					top.dstArray = append(top.dstArray, done)
					hasDone = false
				}
				if top.index < len(top.srcArray) {
					next = top.srcArray[top.index]
					top.index++
					break
				}
				done = ArrayData(top.dstArray)
				hasDone = true
				stack = stack[:len(stack)-1]
			} else {
				if hasDone {
					top.dstObj = append(top.dstObj, Field{Key: top.pending, Value: done})
					hasDone = false
				}
				if top.index < len(top.srcObj) {
					f := top.srcObj[top.index]
					top.index++
					top.pending = f.Key
					next = f.Value
					break
				}
				done = ObjectData(top.dstObj)
				hasDone = true
				stack = stack[:len(stack)-1]
			}
		}
	}
}

// Kept holds Data on behalf of a host (such as metadata or durable call payloads).
type Kept struct {
	Data Data
}

// NewKept wraps d in a Kept container.
func NewKept(d Data) Kept {
	return Kept{Data: d}
}

// IntoInner extracts the wrapped Data and resets the Kept container to DataNull.
func (k *Kept) IntoInner() Data {
	inner := k.Data
	k.Data = NullData()
	return inner
}
