// Package hostfunc provides host-boundary primitives for IsoJS: HostString
// (UTF-16-aware strings, including unpaired surrogates) and host function
// binding, invocation, and value conversion utilities.
package hostfunc

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"
)

const (
	surrogateHighMin = 0xD800
	surrogateHighMax = 0xDBFF
	surrogateLowMin  = 0xDC00
	surrogateLowMax  = 0xDFFF

	maxSafeJSONInt = 9.0e15
	msPerSecond    = 1000
	nsPerMS        = 1_000_000

	// maxTimeMS is the largest magnitude of a valid ECMAScript time value (TimeClip).
	maxTimeMS = 8.64e15

	// InvalidDateString is the ECMAScript string form of a Date whose time value is NaN.
	InvalidDateString = "Invalid Date"
)

// HostString represents a string crossing the host boundary, including strings
// containing unpaired UTF-16 surrogates that have no valid UTF-8 encoding.
// The zero value is an empty, well-formed string.
type HostString struct {
	utf8  string
	utf16 []uint16 // non-nil only when the string contains at least one unpaired surrogate
}

// NewHostString creates a well-formed HostString from a UTF-8 Go string.
func NewHostString(s string) HostString {
	return HostString{utf8: s}
}

// HostStringFromUTF16 constructs a HostString from UTF-16 code units.
// Well-formed sequences are stored as UTF-8; sequences with unpaired surrogates
// retain their exact UTF-16 code units.
func HostStringFromUTF16(units []uint16) HostString {
	// Store valid sequences as UTF-8 and preserve ill-formed UTF-16 code units verbatim.
	if isWellFormedUTF16(units) {
		return HostString{utf8: string(utf16.Decode(units))}
	}
	copied := make([]uint16, len(units))
	copy(copied, units)
	return HostString{utf16: copied}
}

func isWellFormedUTF16(units []uint16) bool {
	for i := 0; i < len(units); i++ {
		u := units[i]
		if u >= surrogateHighMin && u <= surrogateHighMax {
			if i+1 >= len(units) {
				return false
			}
			next := units[i+1]
			if next < surrogateLowMin || next > surrogateLowMax {
				return false
			}
			i++
		} else if u >= surrogateLowMin && u <= surrogateLowMax {
			return false
		}
	}
	return true
}

// AsStr returns the string as UTF-8 when it contains no unpaired surrogates.
func (s HostString) AsStr() (string, bool) {
	if s.utf16 != nil {
		return "", false
	}
	return s.utf8, true
}

// IntoString returns the UTF-8 string when well-formed, matching AsStr.
func (s HostString) IntoString() (string, bool) {
	return s.AsStr()
}

// IsWellFormed reports whether the string has no unpaired surrogates.
func (s HostString) IsWellFormed() bool {
	return s.utf16 == nil
}

// ToStringLossy returns a valid UTF-8 string, replacing unpaired surrogates with U+FFFD.
func (s HostString) ToStringLossy() string {
	if s.utf16 == nil {
		return s.utf8
	}
	return string(utf16.Decode(s.utf16))
}

// ToUTF16 returns the string UTF-16 code units.
func (s HostString) ToUTF16() []uint16 {
	if s.utf16 != nil {
		out := make([]uint16, len(s.utf16))
		copy(out, s.utf16)
		return out
	}
	return utf16.Encode([]rune(s.utf8))
}

// String implements fmt.Stringer using lossy UTF-8 conversion.
func (s HostString) String() string {
	return s.ToStringLossy()
}

// Equal reports whether two HostStrings have identical code units.
func (s HostString) Equal(other HostString) bool {
	if s.utf16 == nil && other.utf16 == nil {
		return s.utf8 == other.utf8
	}
	if s.utf16 != nil && other.utf16 != nil {
		return slices.Equal(s.utf16, other.utf16)
	}
	return false
}

// EqualStr reports whether the HostString is well-formed and equal to other.
func (s HostString) EqualStr(other string) bool {
	return s.utf16 == nil && s.utf8 == other
}

// TypedKind identifies the element kind of a TypedArray or ArrayBuffer/DataView.
type TypedKind uint8

const (
	TypedKindArrayBuffer TypedKind = iota
	TypedKindDataView
	TypedKindInt8
	TypedKindUint8
	TypedKindUint8Clamped
	TypedKindInt16
	TypedKindUint16
	TypedKindInt32
	TypedKindUint32
	TypedKindFloat32
	TypedKindFloat64
	TypedKindBigInt64
	TypedKindBigUint64
)

// Size returns the byte width of one element for this TypedKind.
func (k TypedKind) Size() int {
	switch k {
	case TypedKindArrayBuffer, TypedKindDataView, TypedKindInt8, TypedKindUint8, TypedKindUint8Clamped:
		return 1
	case TypedKindInt16, TypedKindUint16:
		return 2
	case TypedKindInt32, TypedKindUint32, TypedKindFloat32:
		return 4
	case TypedKindFloat64, TypedKindBigInt64, TypedKindBigUint64:
		return 8
	default:
		return 1
	}
}

// Name returns the standard JavaScript constructor name for this TypedKind.
func (k TypedKind) Name() string {
	switch k {
	case TypedKindArrayBuffer:
		return "ArrayBuffer"
	case TypedKindDataView:
		return "DataView"
	case TypedKindInt8:
		return "Int8Array"
	case TypedKindUint8:
		return "Uint8Array"
	case TypedKindUint8Clamped:
		return "Uint8ClampedArray"
	case TypedKindInt16:
		return "Int16Array"
	case TypedKindUint16:
		return "Uint16Array"
	case TypedKindInt32:
		return "Int32Array"
	case TypedKindUint32:
		return "Uint32Array"
	case TypedKindFloat32:
		return "Float32Array"
	case TypedKindFloat64:
		return "Float64Array"
	case TypedKindBigInt64:
		return "BigInt64Array"
	case TypedKindBigUint64:
		return "BigUint64Array"
	default:
		return "TypedArray"
	}
}

// Read decodes a single little-endian element from b as float64.
func (k TypedKind) Read(b []byte) float64 {
	switch k {
	case TypedKindArrayBuffer, TypedKindDataView, TypedKindUint8, TypedKindUint8Clamped:
		return float64(b[0])
	case TypedKindInt8:
		return float64(int8(b[0]))
	case TypedKindInt16:
		return float64(int16(binary.LittleEndian.Uint16(b)))
	case TypedKindUint16:
		return float64(binary.LittleEndian.Uint16(b))
	case TypedKindInt32:
		return float64(int32(binary.LittleEndian.Uint32(b)))
	case TypedKindUint32:
		return float64(binary.LittleEndian.Uint32(b))
	case TypedKindFloat32:
		return float64(math.Float32frombits(binary.LittleEndian.Uint32(b)))
	case TypedKindFloat64:
		return math.Float64frombits(binary.LittleEndian.Uint64(b))
	case TypedKindBigInt64:
		return float64(int64(binary.LittleEndian.Uint64(b)))
	case TypedKindBigUint64:
		return float64(binary.LittleEndian.Uint64(b))
	default:
		return 0
	}
}

type sharedBytes struct {
	mu   sync.Mutex
	data []byte
}

// TypedArray represents an ArrayBuffer, DataView, or typed array view on the host side.
type TypedArray struct {
	kind  TypedKind
	buf   *sharedBytes
	start int
	len   int
}

// NewTypedArray creates a TypedArray of kind over bytes without copying.
// It returns (nil, false) when len(bytes) is not a whole multiple of kind.Size().
func NewTypedArray(kind TypedKind, bytes []byte) (*TypedArray, bool) {
	size := kind.Size()
	if len(bytes)%size != 0 {
		return nil, false
	}
	return &TypedArray{
		kind:  kind,
		buf:   &sharedBytes{data: bytes},
		start: 0,
		len:   len(bytes) / size,
	}, true
}

// TypedArrayFromFloat32 builds a Float32Array from values in little-endian order.
func TypedArrayFromFloat32(values []float32) *TypedArray {
	// Encode each float32 into 4 little-endian bytes.
	buf := make([]byte, len(values)*4)
	for i, v := range values {
		binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(v))
	}
	ta, _ := NewTypedArray(TypedKindFloat32, buf)
	return ta
}

// Kind returns the element kind of the TypedArray.
func (t *TypedArray) Kind() TypedKind { return t.kind }

// Len returns the number of elements (or bytes for an ArrayBuffer).
func (t *TypedArray) Len() int { return t.len }

// IsEmpty reports whether the view has zero elements.
func (t *TypedArray) IsEmpty() bool { return t.len == 0 }

// ByteLen returns the byte length of the view.
func (t *TypedArray) ByteLen() int { return t.len * t.kind.Size() }

// WithBytes invokes fn with a borrowed slice of the view bytes.
func (t *TypedArray) WithBytes(fn func([]byte)) {
	// Lock the backing buffer and pass the bounded view slice to fn.
	if t == nil || t.buf == nil {
		fn(nil)
		return
	}
	t.buf.mu.Lock()
	defer t.buf.mu.Unlock()
	end := t.start + t.ByteLen()
	if t.start < 0 || end > len(t.buf.data) {
		fn(nil)
		return
	}
	fn(t.buf.data[t.start:end])
}

// WithBytesMut invokes fn with a mutable borrowed slice of the view bytes.
func (t *TypedArray) WithBytesMut(fn func([]byte)) {
	t.WithBytes(fn)
}

// ToVec returns a freshly allocated copy of the view bytes.
func (t *TypedArray) ToVec() []byte {
	var out []byte
	t.WithBytes(func(b []byte) {
		out = make([]byte, len(b))
		copy(out, b)
	})
	return out
}

// Values decodes and returns all elements as float64 values.
func (t *TypedArray) Values() []float64 {
	// Decode each element in the view into float64.
	size := t.kind.Size()
	var out []float64
	t.WithBytes(func(b []byte) {
		count := len(b) / size
		out = make([]float64, count)
		for i := range count {
			out[i] = t.kind.Read(b[i*size : (i+1)*size])
		}
	})
	return out
}

// String implements fmt.Stringer.
func (t *TypedArray) String() string {
	return fmt.Sprintf("%s%v", t.kind.Name(), t.Values())
}

// StreamingResponse represents a host-streamed HTTP response crossing the boundary.
type StreamingResponse struct {
	Redirected bool
	Status     int
	StatusText string
	URL        string
}

// HostProperty is an ordered key-value pair on a HostValue object or function.
type HostProperty struct {
	Key   HostString
	Value HostValue
}

// HostEntry is a key-value entry in a HostValue map.
type HostEntry struct {
	Key   HostValue
	Value HostValue
}

// NameValue is a string pair used by URLSearchParams and Headers.
type NameValue struct {
	Name  string
	Value string
}

// HostValueKind discriminates the variant held by a HostValue.
type HostValueKind uint8

const (
	HostUndefined HostValueKind = iota
	HostNull
	HostBool
	HostNumber
	HostKindString
	HostArray
	HostObject
	HostMap
	HostSet
	HostKindFunction
	HostKindDurable
	HostKindNamespace
	HostKindError
	HostKindFailure
	HostKindLocated
	HostDate
	HostRegExp
	HostURL
	HostSearchParams
	HostHeaders
	HostBytes
	HostBuffer
	HostKindTypedArray
	HostResponse
	HostFunctionMarker
	HostInterrupt
)

// HostValue is a value on the host side of the runtime boundary.
// The zero value represents undefined.
type HostValue struct {
	Kind         HostValueKind
	BoolVal      bool
	NumVal       float64
	StrVal       HostString
	ArrayVal     []*HostValue // nil entry denotes a sparse hole
	ObjectVal    []HostProperty
	MapVal       []HostEntry
	SetVal       []HostValue
	FuncVal      *HostFunction
	DurableVal   *DurableFunction
	NamespaceVal *Namespace
	ErrVal       *HostError
	FailureVal   *Failure
	RegExpFlags  string
	URLVal       string
	PairsVal     []NameValue
	BytesVal     []byte
	TypedVal     *TypedArray
	ResponseVal  *StreamingResponse
}

// UndefinedValue returns an undefined HostValue.
func UndefinedValue() HostValue { return HostValue{Kind: HostUndefined} }

// NullValue returns a null HostValue.
func NullValue() HostValue { return HostValue{Kind: HostNull} }

// BoolValue returns a boolean HostValue.
func BoolValue(b bool) HostValue { return HostValue{Kind: HostBool, BoolVal: b} }

// NumberValue returns a numeric HostValue.
func NumberValue(n float64) HostValue { return HostValue{Kind: HostNumber, NumVal: n} }

// StringValue returns a string HostValue from a UTF-8 Go string.
func StringValue(s string) HostValue {
	return HostValue{Kind: HostKindString, StrVal: NewHostString(s)}
}

// HostStringValue returns a string HostValue preserving unpaired surrogates.
func HostStringValue(s HostString) HostValue {
	return HostValue{Kind: HostKindString, StrVal: s}
}

// ArrayValue creates a dense array HostValue from items.
func ArrayValue(items ...HostValue) HostValue {
	out := make([]*HostValue, len(items))
	for i := range items {
		v := items[i]
		out[i] = &v
	}
	return HostValue{Kind: HostArray, ArrayVal: out}
}

// SparseArrayValue creates an array HostValue that may contain nil holes.
func SparseArrayValue(items []*HostValue) HostValue {
	return HostValue{Kind: HostArray, ArrayVal: items}
}

// ObjectValue creates an object HostValue from ordered properties.
func ObjectValue(fields ...HostProperty) HostValue {
	return HostValue{Kind: HostObject, ObjectVal: fields}
}

// MapValue creates a Map HostValue from key-value entries.
func MapValue(entries ...HostEntry) HostValue {
	return HostValue{Kind: HostMap, MapVal: entries}
}

// SetValue creates a Set HostValue from items.
func SetValue(items ...HostValue) HostValue {
	return HostValue{Kind: HostSet, SetVal: items}
}

// FunctionValue wraps a HostFunction in a HostValue.
func FunctionValue(fn *HostFunction) HostValue {
	return HostValue{Kind: HostKindFunction, FuncVal: fn}
}

// DurableValue wraps a DurableFunction in a HostValue.
func DurableValue(fn *DurableFunction) HostValue {
	return HostValue{Kind: HostKindDurable, DurableVal: fn}
}

// NamespaceValue wraps a Namespace in a HostValue.
func NamespaceValue(ns *Namespace) HostValue {
	return HostValue{Kind: HostKindNamespace, NamespaceVal: ns}
}

// ErrorValue wraps a HostError in a HostValue.
func ErrorValue(err *HostError) HostValue {
	return HostValue{Kind: HostKindError, ErrVal: err}
}

// FailureValue wraps a Failure in a HostValue.
func FailureValue(f *Failure) HostValue {
	return HostValue{Kind: HostKindFailure, FailureVal: f}
}

// DateValue returns a Date HostValue from milliseconds since the Unix epoch.
func DateValue(ms float64) HostValue {
	return HostValue{Kind: HostDate, NumVal: ms}
}

// RegExpValue returns a RegExp HostValue.
func RegExpValue(source HostString, flags string) HostValue {
	return HostValue{Kind: HostRegExp, StrVal: source, RegExpFlags: flags}
}

// URLValue returns a URL HostValue by its href.
func URLValue(href string) HostValue {
	return HostValue{Kind: HostURL, URLVal: href}
}

// SearchParamsValue returns a URLSearchParams HostValue.
func SearchParamsValue(pairs []NameValue) HostValue {
	return HostValue{Kind: HostSearchParams, PairsVal: pairs}
}

// HeadersValue returns a Headers HostValue.
func HeadersValue(entries []NameValue) HostValue {
	return HostValue{Kind: HostHeaders, PairsVal: entries}
}

// BytesValue returns a Uint8Array bytes HostValue.
func BytesValue(data []byte) HostValue {
	return HostValue{Kind: HostBytes, BytesVal: data}
}

// BufferValue returns a Node Buffer HostValue.
func BufferValue(data []byte) HostValue {
	return HostValue{Kind: HostBuffer, BytesVal: data}
}

// TypedArrayValue wraps a TypedArray in a HostValue.
func TypedArrayValue(ta *TypedArray) HostValue {
	return HostValue{Kind: HostKindTypedArray, TypedVal: ta}
}

// ResponseValue wraps a StreamingResponse in a HostValue.
func ResponseValue(resp *StreamingResponse) HostValue {
	return HostValue{Kind: HostResponse, ResponseVal: resp}
}

// FunctionMarkerValue returns a HostFunctionMarker sentinel value.
func FunctionMarkerValue() HostValue { return HostValue{Kind: HostFunctionMarker} }

// InterruptValue returns a HostInterrupt sentinel value.
func InterruptValue() HostValue { return HostValue{Kind: HostInterrupt} }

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

// HostValueFromJSON converts a decoded JSON value into a HostValue.
func HostValueFromJSON(val any) HostValue {
	switch x := val.(type) {
	case nil:
		return NullValue()
	case bool:
		return BoolValue(x)
	case float64:
		return NumberValue(x)
	case int:
		return NumberValue(float64(x))
	case int64:
		return NumberValue(float64(x))
	case json.Number:
		f, err := x.Float64()
		if err != nil {
			return NumberValue(math.NaN())
		}
		return NumberValue(f)
	case string:
		return StringValue(x)
	case []any:
		items := make([]*HostValue, len(x))
		for i, elem := range x {
			hv := HostValueFromJSON(elem)
			items[i] = &hv
		}
		return SparseArrayValue(items)
	case map[string]any:
		// Sort keys for deterministic property ordering.
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		fields := make([]HostProperty, len(keys))
		for i, k := range keys {
			fields[i] = HostProperty{Key: NewHostString(k), Value: HostValueFromJSON(x[k])}
		}
		return ObjectValue(fields...)
	default:
		return UndefinedValue()
	}
}

// HostValueFromJSONBytes parses JSON bytes into a HostValue.
func HostValueFromJSONBytes(data []byte) (HostValue, error) {
	var raw any
	if err := json.Unmarshal(data, &raw); err != nil {
		return UndefinedValue(), err
	}
	return HostValueFromJSON(raw), nil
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

// IsValidTime reports whether ms is a finite ECMAScript time value within
// ±8.64e15 milliseconds of the Unix epoch (the TimeClip range).
func IsValidTime(ms float64) bool {
	return !math.IsNaN(ms) && math.Abs(ms) <= maxTimeMS
}

// FormatISOString formats epoch milliseconds as an ECMAScript Date ISO string,
// using a signed 6-digit year outside the range 0000..9999. Time values outside
// the valid range (see IsValidTime) format as InvalidDateString.
func FormatISOString(ms float64) string {
	if !IsValidTime(ms) {
		return InvalidDateString
	}

	// Split epoch milliseconds into whole seconds and non-negative sub-second ms.
	whole := int64(math.Trunc(ms))
	sec := whole / msPerSecond
	remMS := whole % msPerSecond
	if remMS < 0 {
		remMS += msPerSecond
		sec--
	}
	t := time.Unix(sec, remMS*nsPerMS).UTC()
	year := t.Year()
	if year >= 0 && year <= 9999 {
		return fmt.Sprintf("%04d-%02d-%02dT%02d:%02d:%02d.%03dZ",
			year, t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond()/nsPerMS)
	}

	// Format extended years outside 0000..9999 with signed 6-digit year.
	sign := "+"
	if year < 0 {
		sign = "-"
		year = -year
	}
	return fmt.Sprintf("%s%06d-%02d-%02dT%02d:%02d:%02d.%03dZ",
		sign, year, t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond()/nsPerMS)
}

// HostError represents an error crossing the host boundary, with its standard name,
// message, optional cause, and own properties.
type HostError struct {
	Name    HostString
	Message HostString
	Cause   *HostValue
	Fields  []HostProperty
}

// NewHostError constructs an Error with the given message.
func NewHostError(message string) *HostError {
	return NamedHostError("Error", message)
}

// NamedHostError constructs an error with the given standard error name and message.
func NamedHostError(name, message string) *HostError {
	return &HostError{
		Name:    NewHostString(name),
		Message: NewHostString(message),
	}
}

// LocatedHostError creates a HostValue representing a standard error located at the call site.
func LocatedHostError(name, message string) HostValue {
	return HostValue{
		Kind:   HostKindLocated,
		ErrVal: NamedHostError(name, message),
	}
}

// WithCause attaches a cause value to the error and returns the receiver.
func (e *HostError) WithCause(cause HostValue) *HostError {
	c := cause
	e.Cause = &c
	return e
}

// WithField appends an own property to the error and returns the receiver.
func (e *HostError) WithField(key string, value HostValue) *HostError {
	e.Fields = append(e.Fields, HostProperty{Key: NewHostString(key), Value: value})
	return e
}

// Error implements the error interface.
func (e *HostError) Error() string {
	if e.Message.EqualStr("") {
		return e.Name.String()
	}
	return fmt.Sprintf("%s: %s", e.Name, e.Message)
}

// Failure represents a structured diagnostic failure with a kind, message, and suggestions.
type Failure struct {
	Kind        string
	Message     HostString
	Suggestions []HostString
}

// NewFailure creates a Failure with the given diagnostic kind and message.
func NewFailure(kind, message string) *Failure {
	return &Failure{
		Kind:    kind,
		Message: NewHostString(message),
	}
}

// MissingFailure creates a default ExecutionFailure for a missing namespace path.
func MissingFailure(message string) *Failure {
	return NewFailure("ExecutionFailure", message)
}

// WithKind overrides the failure diagnostic kind.
func (f *Failure) WithKind(kind string) *Failure {
	f.Kind = kind
	return f
}

// WithSuggestions sets the failure suggestions list.
func (f *Failure) WithSuggestions(suggestions ...string) *Failure {
	// Convert each suggestion string into a HostString.
	out := make([]HostString, len(suggestions))
	for i, s := range suggestions {
		out[i] = NewHostString(s)
	}
	f.Suggestions = out
	return f
}

// Error implements the error interface.
func (f *Failure) Error() string {
	return f.Message.ToStringLossy()
}

// HostResult is the outcome of a host function call: either a returned Value or a Thrown value.
type HostResult struct {
	Value  HostValue
	Thrown *HostValue
}

// OkResult returns a successful HostResult carrying v.
func OkResult(v HostValue) HostResult {
	return HostResult{Value: v}
}

// ErrResult returns a throwing HostResult carrying thrown.
func ErrResult(thrown HostValue) HostResult {
	t := thrown
	return HostResult{Thrown: &t}
}

// IsErr reports whether the HostResult represents a thrown value.
func (r HostResult) IsErr() bool { return r.Thrown != nil }

// ReturnedKind identifies how a synchronous host function result reaches the program.
type ReturnedKind uint8

const (
	// ReturnedNow delivers a HostResult immediately.
	ReturnedNow ReturnedKind = iota
	// ReturnedPending delivers a promise backed by asynchronous work.
	ReturnedPending
	// ReturnedBlock blocks the program before its next statement until work finishes.
	ReturnedBlock
)

// Returned is the return type of a synchronous host function.
type Returned struct {
	Kind   ReturnedKind
	Now    HostResult
	Future func(context.Context) HostResult
}

// ReturnNow wraps an immediate HostResult.
func ReturnNow(res HostResult) Returned {
	return Returned{Kind: ReturnedNow, Now: res}
}

// ReturnValue wraps an immediate successful HostValue.
func ReturnValue(v HostValue) Returned {
	return Returned{Kind: ReturnedNow, Now: OkResult(v)}
}

// ReturnPending wraps asynchronous work that becomes a promise in the program.
func ReturnPending(fn func(context.Context) HostResult) Returned {
	return Returned{Kind: ReturnedPending, Future: fn}
}

// ReturnBlock wraps asynchronous work that blocks the next statement.
func ReturnBlock(fn func(context.Context) HostResult) Returned {
	return Returned{Kind: ReturnedBlock, Future: fn}
}

type callSite struct {
	offset     uint32
	lineOffset uint32
	code       string
}

// Call carries metadata for an invocation of a host function.
type Call struct {
	runID      string
	callID     uint64
	suspending *atomic.Bool
	site       *callSite
	raw        []HostString
}

// NewCall constructs a Call for runID and callID.
func NewCall(runID string, callID uint64, suspending *atomic.Bool) *Call {
	return &Call{
		runID:      runID,
		callID:     callID,
		suspending: suspending,
	}
}

// WithSite attaches source location metadata to the Call.
func (c *Call) WithSite(offset, lineOffset uint32, code string) *Call {
	cp := *c
	cp.site = &callSite{offset: offset, lineOffset: lineOffset, code: code}
	return &cp
}

// WithRawStrings attaches tagged-template raw strings to the Call.
func (c *Call) WithRawStrings(raw []HostString) *Call {
	// Copy the caller slice so the Call owns its raw template strings.
	cp := *c
	if raw != nil {
		cp.raw = make([]HostString, len(raw))
		copy(cp.raw, raw)
	} else {
		cp.raw = nil
	}
	return &cp
}

// RawStrings returns a copy of the tagged template raw strings, if any.
func (c *Call) RawStrings() ([]HostString, bool) {
	// Return a defensive copy so callers cannot mutate Call state.
	if c == nil || c.raw == nil {
		return nil, false
	}
	out := make([]HostString, len(c.raw))
	copy(out, c.raw)
	return out, true
}

// Location returns the 1-based line and column of the call site in the source.
func (c *Call) Location() (line, col uint32, ok bool) {
	// Clamp offset to source length and scan newlines to compute 1-based line and column.
	if c == nil || c.site == nil {
		return 0, 0, false
	}
	code := c.site.code
	off := int(c.site.offset)
	if off > len(code) {
		off = len(code)
	}
	line = 1 + c.site.lineOffset
	col = 1
	for i := 0; i < off; i++ {
		if code[i] == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return line, col, true
}

// Key returns the call stable identifier "<runId>:<callId>".
func (c *Call) Key() string {
	return fmt.Sprintf("%s:%d", c.runID, c.callID)
}

// Suspending reports whether the run is currently suspending.
func (c *Call) Suspending() bool {
	if c == nil || c.suspending == nil {
		return false
	}
	return c.suspending.Load()
}

// String implements fmt.Stringer.
func (c *Call) String() string {
	return fmt.Sprintf("Call(%s)", c.Key())
}

// DurableCall carries the Call metadata together with the arguments passed to a DurableFunction.
type DurableCall struct {
	*Call
	Args []HostValue
}

// CallType describes how calls to a HostFunction interact with the program.
type CallType uint8

const (
	// CallTypeSync runs synchronously and returns a value or pending promise.
	CallTypeSync CallType = iota
	// CallTypeAsync immediately hands the program a promise.
	CallTypeAsync
	// CallTypeSyncThenable runs synchronously and attaches hidden then/catch/finally to object results.
	CallTypeSyncThenable
)

// SuspendGuard prevents a run from suspending while active and attached to a reachable HostFunction.
type SuspendGuard struct {
	active            atomic.Bool
	reason            string
	streamingResponse bool
}

// NewSuspendGuard creates an active SuspendGuard with the given refusal reason.
func NewSuspendGuard(reason string) *SuspendGuard {
	g := &SuspendGuard{reason: reason}
	g.active.Store(true)
	return g
}

// Release marks the guarded resource as closed so suspension may proceed.
func (g *SuspendGuard) Release() {
	g.active.Store(false)
}

// IsActive reports whether this guard still blocks suspension.
func (g *SuspendGuard) IsActive() bool {
	return g.active.Load()
}

// Reason returns the reason associated with this guard.
func (g *SuspendGuard) Reason() string {
	return g.reason
}

// SnapshotEncode encodes a host value containing host functions into plain data for snapshotting.
type SnapshotEncode func(*HostValue) (HostValue, *HostError)

// SnapshotDecode restores a host value from snapshot data upon resume.
type SnapshotDecode func(HostValue) HostValue

// SnapshotHooks holds encode and decode callbacks for preserving host functions across snapshots.
type SnapshotHooks struct {
	Encode SnapshotEncode
	Decode SnapshotDecode
}

// SyncHostFunc is the callback signature for synchronous host functions.
type SyncHostFunc func(args []HostValue, call *Call) Returned

// AsyncHostFunc is the callback signature for asynchronous host functions.
type AsyncHostFunc func(ctx context.Context, args []HostValue, call *Call) HostResult

// DirectHostFunc is the callback signature for direct in-place host functions.
type DirectHostFunc func(args []HostValue, call *Call) HostResult

type hostBodyKind uint8

const (
	bodySync hostBodyKind = iota
	bodyAsync
	bodyDirect
	bodyLost
)

// HostFunction defines a callable function exposed to programs by the host.
type HostFunction struct {
	name           string
	length         uint8
	bodyKind       hostBodyKind
	syncFn         SyncHostFunc
	asyncFn        AsyncHostFunc
	directFn       DirectHostFunc
	lostMessage    string
	thenable       bool
	idempotent     bool
	constructible  bool
	takesFunctions bool
	snapshot       *SnapshotHooks
	ownName        bool
	properties     []HostProperty
	suspendGuard   *SuspendGuard
}

// NewHostFunction creates a synchronous HostFunction.
func NewHostFunction(fn SyncHostFunc) *HostFunction {
	return &HostFunction{
		bodyKind: bodySync,
		syncFn:   fn,
	}
}

// NewAsyncHostFunction creates an asynchronous HostFunction.
func NewAsyncHostFunction(fn AsyncHostFunc) *HostFunction {
	return &HostFunction{
		bodyKind: bodyAsync,
		asyncFn:  fn,
	}
}

// NewDirectHostFunction creates a direct synchronous HostFunction.
func NewDirectHostFunction(fn DirectHostFunc) *HostFunction {
	return &HostFunction{
		bodyKind: bodyDirect,
		directFn: fn,
	}
}

func (f *HostFunction) clone() *HostFunction {
	cp := *f
	return &cp
}

// Named returns a copy of f with its own Function.prototype.name set.
func (f *HostFunction) Named(name string) *HostFunction {
	// Copy the function descriptor and mark its name as explicit.
	cp := f.clone()
	cp.name = name
	cp.ownName = true
	return cp
}

// Length returns a copy of f with its Function.prototype.length set.
func (f *HostFunction) Length(length uint8) *HostFunction {
	cp := f.clone()
	cp.length = length
	return cp
}

// Thenable marks a synchronous function as sync-thenable. It panics on async functions.
func (f *HostFunction) Thenable() *HostFunction {
	// Reject async functions because sync-thenable only applies to synchronous calls.
	if f.bodyKind == bodyAsync {
		panic("A sync-thenable function is synchronous.")
	}
	cp := f.clone()
	cp.thenable = true
	return cp
}

// Idempotent marks an async function as safe to re-run after resume. It panics on sync functions.
func (f *HostFunction) Idempotent() *HostFunction {
	// Reject non-async functions because idempotent only applies to async calls.
	if f.bodyKind != bodyAsync {
		panic("idempotent applies only to async functions.")
	}
	cp := f.clone()
	cp.idempotent = true
	return cp
}

// Constructible allows the function to be called with new.
func (f *HostFunction) Constructible() *HostFunction {
	cp := f.clone()
	cp.constructible = true
	return cp
}

// TakesFunctions allows host functions inside arguments to be passed back intact.
func (f *HostFunction) TakesFunctions() *HostFunction {
	cp := f.clone()
	cp.takesFunctions = true
	return cp
}

// Properties attaches own properties to the function object.
func (f *HostFunction) Properties(props ...HostProperty) *HostFunction {
	// Copy the properties slice so later caller mutations do not affect f.
	cp := f.clone()
	cp.properties = make([]HostProperty, len(props))
	copy(cp.properties, props)
	return cp
}

// Snapshot attaches encode/decode hooks for saving and restoring returned functions.
func (f *HostFunction) Snapshot(encode SnapshotEncode, decode SnapshotDecode) *HostFunction {
	cp := f.clone()
	cp.snapshot = &SnapshotHooks{Encode: encode, Decode: decode}
	return cp
}

// BlocksSuspend attaches a SuspendGuard to the function.
func (f *HostFunction) BlocksSuspend(guard *SuspendGuard) *HostFunction {
	cp := f.clone()
	cp.suspendGuard = guard
	return cp
}

// Name returns the function name.
func (f *HostFunction) Name() string { return f.name }

// CallType returns how calls to this function reach the program.
func (f *HostFunction) CallType() CallType {
	if f.bodyKind == bodyAsync {
		return CallTypeAsync
	}
	if f.thenable {
		return CallTypeSyncThenable
	}
	return CallTypeSync
}

// IsAsync reports whether the function is asynchronous.
func (f *HostFunction) IsAsync() bool { return f.bodyKind == bodyAsync }

// IsIdempotent reports whether the function is marked idempotent.
func (f *HostFunction) IsIdempotent() bool { return f.idempotent }

// IsConstructible reports whether the function may be invoked with new.
func (f *HostFunction) IsConstructible() bool { return f.constructible }

// AcceptsFunctions reports whether the function accepts host functions in arguments.
func (f *HostFunction) AcceptsFunctions() bool { return f.takesFunctions }

// GetProperties returns a copy of the function own properties.
func (f *HostFunction) GetProperties() []HostProperty {
	out := make([]HostProperty, len(f.properties))
	copy(out, f.properties)
	return out
}

// SuspendGuard returns the attached SuspendGuard, if any.
func (f *HostFunction) SuspendGuard() *SuspendGuard { return f.suspendGuard }

// SnapshotHooks returns the attached SnapshotHooks, if any.
func (f *HostFunction) SnapshotHooks() *SnapshotHooks { return f.snapshot }

// CallSync invokes a synchronous or direct host function.
func (f *HostFunction) CallSync(args []HostValue, call *Call) Returned {
	switch f.bodyKind {
	case bodySync:
		return f.syncFn(args, call)
	case bodyDirect:
		return ReturnNow(f.directFn(args, call))
	case bodyLost:
		return ReturnNow(ErrResult(ErrorValue(NewHostError(f.lostMessage))))
	default:
		return ReturnPending(func(ctx context.Context) HostResult {
			return f.asyncFn(ctx, args, call)
		})
	}
}

// CallAsync invokes an asynchronous host function.
func (f *HostFunction) CallAsync(ctx context.Context, args []HostValue, call *Call) HostResult {
	// Run async bodies directly; adapt sync bodies by awaiting any pending future.
	if f.bodyKind == bodyAsync {
		return f.asyncFn(ctx, args, call)
	}
	ret := f.CallSync(args, call)
	if ret.Kind == ReturnedNow {
		return ret.Now
	}
	return ret.Future(ctx)
}

// String implements fmt.Stringer.
func (f *HostFunction) String() string {
	return fmt.Sprintf("[Function %s]", f.name)
}

// DurableStartFunc begins durable work and returns serializable state data or a thrown value.
type DurableStartFunc func(ctx context.Context, args []HostValue, call *Call) (any, *HostValue)

// DurableWaitFunc awaits the completion of durable work using its saved state data.
type DurableWaitFunc func(ctx context.Context, data any, call DurableCall) HostResult

// DurableCancelFunc cancels durable work when a run is interrupted or ends early.
type DurableCancelFunc func(ctx context.Context, data any, call DurableCall)

// DurableFunction represents a host function whose work persists across suspend and resume.
type DurableFunction struct {
	Start      DurableStartFunc
	Wait       DurableWaitFunc
	Cancel     DurableCancelFunc
	properties []HostProperty
}

// NewDurableFunction constructs a DurableFunction from start, wait, and cancel handlers.
func NewDurableFunction(start DurableStartFunc, wait DurableWaitFunc, cancel DurableCancelFunc) *DurableFunction {
	return &DurableFunction{
		Start:  start,
		Wait:   wait,
		Cancel: cancel,
	}
}

// Properties returns a copy of the durable function with the given own properties.
func (d *DurableFunction) Properties(props ...HostProperty) *DurableFunction {
	// Copy the properties slice so later caller mutations do not affect d.
	cp := *d
	cp.properties = make([]HostProperty, len(props))
	copy(cp.properties, props)
	return &cp
}

// GetProperties returns a copy of the durable function own properties.
func (d *DurableFunction) GetProperties() []HostProperty {
	out := make([]HostProperty, len(d.properties))
	copy(out, d.properties)
	return out
}

// String implements fmt.Stringer.
func (d *DurableFunction) String() string {
	return "[DurableFunction]"
}

// ResolvedKind identifies the outcome of resolving a Namespace path.
type ResolvedKind uint8

const (
	ResolvedFunction ResolvedKind = iota
	ResolvedDurable
	ResolvedMissing
)

// Resolved is the result of resolving a path in a Namespace.
type Resolved struct {
	Kind     ResolvedKind
	Function *HostFunction
	Durable  *DurableFunction
	Missing  *Failure
}

// ResolveFunction wraps a HostFunction as a Resolved outcome.
func ResolveFunction(fn *HostFunction) Resolved {
	return Resolved{Kind: ResolvedFunction, Function: fn}
}

// ResolveDurable wraps a DurableFunction as a Resolved outcome.
func ResolveDurable(fn *DurableFunction) Resolved {
	return Resolved{Kind: ResolvedDurable, Durable: fn}
}

// ResolveMissing wraps a Failure as a Resolved outcome.
func ResolveMissing(f *Failure) Resolved {
	return Resolved{Kind: ResolvedMissing, Missing: f}
}

// NamespaceKeysFunc lists keys under a namespace path, or returns a thrown HostValue.
type NamespaceKeysFunc func(path []HostString) ([]HostString, *HostValue)

// NamespaceResolveFunc resolves a namespace path to a function or missing failure.
type NamespaceResolveFunc func(path []HostString) Resolved

// Namespace represents a lazy path-addressed object of host functions.
type Namespace struct {
	keysFn    NamespaceKeysFunc
	resolveFn NamespaceResolveFunc
}

// NewNamespace creates a Namespace from keys and resolve callbacks.
func NewNamespace(keys NamespaceKeysFunc, resolve NamespaceResolveFunc) *Namespace {
	return &Namespace{
		keysFn:    keys,
		resolveFn: resolve,
	}
}

// Keys lists the member names under path.
func (n *Namespace) Keys(path []HostString) ([]HostString, *HostValue) {
	return n.keysFn(path)
}

// Resolve resolves path to a HostFunction, DurableFunction, or Failure.
func (n *Namespace) Resolve(path []HostString) Resolved {
	return n.resolveFn(path)
}

// String implements fmt.Stringer.
func (n *Namespace) String() string {
	return "[Namespace]"
}
