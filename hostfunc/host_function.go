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
	"sync"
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
	// TypedKindArrayBuffer is the kind of an ArrayBuffer.
	TypedKindArrayBuffer TypedKind = iota
	// TypedKindDataView is the kind of a DataView.
	TypedKindDataView
	// TypedKindInt8 is the kind of an Int8Array.
	TypedKindInt8
	// TypedKindUint8 is the kind of a Uint8Array.
	TypedKindUint8
	// TypedKindUint8Clamped is the kind of a Uint8ClampedArray.
	TypedKindUint8Clamped
	// TypedKindInt16 is the kind of an Int16Array.
	TypedKindInt16
	// TypedKindUint16 is the kind of a Uint16Array.
	TypedKindUint16
	// TypedKindInt32 is the kind of an Int32Array.
	TypedKindInt32
	// TypedKindUint32 is the kind of a Uint32Array.
	TypedKindUint32
	// TypedKindFloat32 is the kind of a Float32Array.
	TypedKindFloat32
	// TypedKindFloat64 is the kind of a Float64Array.
	TypedKindFloat64
	// TypedKindBigInt64 is the kind of a BigInt64Array.
	TypedKindBigInt64
	// TypedKindBigUint64 is the kind of a BigUint64Array.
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

// HostValueKind discriminates the variant held by a HostValue.
type HostValueKind uint8

const (
	// HostUndefined is the undefined value.
	HostUndefined HostValueKind = iota
	// HostNull is the null value.
	HostNull
	// HostBool is a boolean.
	HostBool
	// HostNumber is a number.
	HostNumber
	// HostKindString is a string.
	HostKindString
	// HostArray is an array.
	HostArray
	// HostObject is a plain object.
	HostObject
	// HostMap is a Map.
	HostMap
	// HostSet is a Set.
	HostSet
	// HostKindFunction is a host function.
	HostKindFunction
	// HostKindDurable is a durable host function.
	HostKindDurable
	// HostKindNamespace is a namespace of host functions.
	HostKindNamespace
	// HostKindError is an error.
	HostKindError
	// HostKindFailure is a failure.
	HostKindFailure
	// HostKindLocated is a value with a source location.
	HostKindLocated
	// HostDate is a Date.
	HostDate
	// HostRegExp is a RegExp.
	HostRegExp
	// HostURL is a URL.
	HostURL
	// HostSearchParams is a URLSearchParams.
	HostSearchParams
	// HostHeaders is a Headers.
	HostHeaders
	// HostBytes is a byte buffer.
	HostBytes
	// HostBuffer is a Node style Buffer.
	HostBuffer
	// HostKindTypedArray is a typed array.
	HostKindTypedArray
	// HostResponse is a streaming response.
	HostResponse
	// HostFunctionMarker marks a function as a host function in a snapshot.
	HostFunctionMarker
	// HostInterrupt is an interrupt request.
	HostInterrupt
)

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

// IsValidTime reports whether ms is a finite ECMAScript time value within
// ±8.64e15 milliseconds of the Unix epoch (the TimeClip range).
func IsValidTime(ms float64) bool {
	return !math.IsNaN(ms) && math.Abs(ms) <= maxTimeMS
}

// FormatISOString formats epoch milliseconds as an ECMAScript Date ISO string,
// using a signed 6-digit year outside the range 0000..9999. Time values outside
// the valid range (see IsValidTime) format as InvalidDateString.
func FormatISOString(ms float64) string {
	// Report an invalid time as the invalid date string.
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

// MissingFailure creates a default ExecutionFailure for a missing namespace path.
func MissingFailure(message string) *Failure {
	return NewFailure("ExecutionFailure", message)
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

// SnapshotEncode encodes a host value containing host functions into plain data for snapshotting.
type SnapshotEncode func(*HostValue) (HostValue, *HostError)

// SnapshotDecode restores a host value from snapshot data upon resume.
type SnapshotDecode func(HostValue) HostValue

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

// DurableStartFunc begins durable work and returns serializable state data or a thrown value.
type DurableStartFunc func(ctx context.Context, args []HostValue, call *Call) (any, *HostValue)

// DurableWaitFunc awaits the completion of durable work using its saved state data.
type DurableWaitFunc func(ctx context.Context, data any, call DurableCall) HostResult

// DurableCancelFunc cancels durable work when a run is interrupted or ends early.
type DurableCancelFunc func(ctx context.Context, data any, call DurableCall)

// ResolvedKind identifies the outcome of resolving a Namespace path.
type ResolvedKind uint8

const (
	// ResolvedFunction is a resolved host function.
	ResolvedFunction ResolvedKind = iota
	// ResolvedDurable is a resolved durable function.
	ResolvedDurable
	// ResolvedMissing is a path that resolved to nothing.
	ResolvedMissing
)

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
