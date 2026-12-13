package core

import (
	"bytes"
	"math"
	"strconv"
	"strings"
)

// ValueKind identifies the runtime variant held by a HostValue.
type ValueKind uint8

const (
	// KindUndefined is the undefined value.
	KindUndefined ValueKind = iota
	// KindNull is the null value.
	KindNull
	// KindBool is a boolean.
	KindBool
	// KindNumber is a number.
	KindNumber
	// KindString is a string.
	KindString
	// KindBytes is a byte sequence.
	KindBytes
	// KindArray is an array.
	KindArray
	// KindObject is an object.
	KindObject
	// KindFunction is a host function.
	KindFunction
	// KindDirectFunction is a host function that runs on the evaluation context.
	KindDirectFunction
	// KindMarkedFunction is a placeholder for a script function.
	KindMarkedFunction
	// KindSecretHandle is a handle to a secret kept on the host.
	KindSecretHandle
	// KindResponse is an HTTP response.
	KindResponse
	// KindError is an error.
	KindError
)

// KindFunctionMarker is an alias of KindMarkedFunction for script function placeholders.
const KindFunctionMarker = KindMarkedFunction

// HostField is one ordered key/value entry inside an object HostValue.
type HostField struct {
	// Key is the field name.
	Key string
	// Value is the field value.
	Value HostValue
}

// ObjectField is an alias of HostField.
type ObjectField = HostField

// HostFunc is a synchronous host function callable from a script.
type HostFunc func(args []HostValue, call *CallContext) (HostValue, error)

// EvalContext provides low-level VM access for direct host functions such as boot loaders.
type EvalContext interface {
	// EvalCompiled compiles and evaluates the module.
	EvalCompiled(module CompiledModule) (HostValue, error)
	// Keys returns the property names of val.
	Keys(val HostValue) []string
	// Get reads the property key of obj.
	Get(obj HostValue, key string) (HostValue, error)
	// SetGlobal sets the global name to val.
	SetGlobal(name string, val HostValue) error
}

// DirectHostFunc is a host function that operates directly on the VM evaluation context.
type DirectHostFunc func(ctx EvalContext, args []HostValue) (HostValue, error)

// Undefined returns the undefined HostValue.
func Undefined() HostValue { return HostValue{Kind: KindUndefined} }

// Null returns the null HostValue.
func Null() HostValue { return HostValue{Kind: KindNull} }

// NullValue is an alias of Null.
func NullValue() HostValue { return Null() }

// BoolValue constructs a boolean HostValue.
func BoolValue(v bool) HostValue { return HostValue{Kind: KindBool, Bool: v} }

// NumberValue constructs a numeric HostValue.
func NumberValue(v float64) HostValue { return HostValue{Kind: KindNumber, Number: v} }

// StringValue constructs a string HostValue.
func StringValue(v string) HostValue { return HostValue{Kind: KindString, Str: v} }

// BytesValue constructs a byte-slice HostValue, copying the input bytes.
func BytesValue(v []byte) HostValue {
	return HostValue{Kind: KindBytes, Bytes: bytes.Clone(v)}
}

// ArrayValue constructs an array HostValue.
func ArrayValue(items []HostValue) HostValue { return HostValue{Kind: KindArray, Array: items} }

// ObjectValue constructs an object HostValue with ordered fields.
// Pass an existing slice with ObjectValue(fields...).
func ObjectValue(fields ...HostField) HostValue {
	return HostValue{Kind: KindObject, Object: fields}
}

// FuncValue constructs a function HostValue backed by a HostFunction.
func FuncValue(fn *HostFunction) HostValue { return HostValue{Kind: KindFunction, Func: fn} }

// FunctionValue constructs a function HostValue backed by a synchronous HostFunc.
func FunctionValue(fn HostFunc) HostValue { return HostValue{Kind: KindFunction, CallFn: fn} }

// DirectFunctionValue constructs a direct host function HostValue.
func DirectFunctionValue(fn DirectHostFunc) HostValue {
	return HostValue{Kind: KindDirectFunction, DirectFunc: fn}
}

// MarkedFunctionValue constructs a marker representing the script function with the given id.
func MarkedFunctionValue(id uint64) HostValue {
	return HostValue{Kind: KindMarkedFunction, MarkerID: id}
}

// FunctionMarker returns an anonymous placeholder representing a script function.
func FunctionMarker() HostValue { return HostValue{Kind: KindMarkedFunction} }

// SecretHandleValue constructs an opaque secret handle HostValue.
func SecretHandleValue(id uint64) HostValue {
	return HostValue{Kind: KindSecretHandle, SecretID: id}
}

// ResponseValue wraps a StreamingResponse as a HostValue.
func ResponseValue(r *StreamingResponse) HostValue {
	return HostValue{Kind: KindResponse, Response: r}
}

// LocatedError constructs a host error tagged for call-site location attribution.
func LocatedError(kind, message string) HostValue {
	return HostValue{Kind: KindError, ErrKind: kind, ErrMsg: message, Located: true}
}

// NullData returns Data holding null.
func NullData() Data { return Data{Value: Null()} }

// writeJSONString writes s as a JSON string the way JSON.stringify does:
// it escapes only the quote, the backslash, and control characters, and
// leaves <, >, & and U+2028/U+2029 as they are.
func writeJSONString(buf *bytes.Buffer, s string) {
	// Copy runs of plain bytes and escape each special byte between them.
	const hex = "0123456789abcdef"
	buf.WriteByte('"')
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x20 && c != '"' && c != '\\' {
			continue
		}
		buf.WriteString(s[start:i])
		switch c {
		case '"':
			buf.WriteString(`\"`)
		case '\\':
			buf.WriteString(`\\`)
		case '\b':
			buf.WriteString(`\b`)
		case '\f':
			buf.WriteString(`\f`)
		case '\n':
			buf.WriteString(`\n`)
		case '\r':
			buf.WriteString(`\r`)
		case '\t':
			buf.WriteString(`\t`)
		default:
			buf.WriteString(`\u00`)
			buf.WriteByte(hex[c>>4])
			buf.WriteByte(hex[c&0xf])
		}
		start = i + 1
	}
	buf.WriteString(s[start:])
	buf.WriteByte('"')
}

// jsonIntLimit bounds the integers written as integer text: psychoscript's
// data_number makes an integral number below it an i64.
const jsonIntLimit = 9.2e18

// writeJSONNumber writes a finite number as psychoscript's host JSON does: an
// integer below jsonIntLimit as integer text (-0 as 0), and any other number
// as serde_json writes an f64. That is the shortest round-trip digits, plain
// when the decimal point falls within 16 digits or within 5 leading zeros,
// otherwise in exponent form with a signed exponent (1e+21, 1.5e-6).
func writeJSONNumber(buf *bytes.Buffer, n float64) {
	// Write an integer in the i64 range as integer text.
	if n == math.Trunc(n) && math.Abs(n) < jsonIntLimit {
		buf.WriteString(strconv.FormatInt(int64(n), 10))
		return
	}
	if n < 0 {
		buf.WriteByte('-')
		n = -n
	}

	// Split the shortest digits and the decimal point position kk, so the
	// value is 0.digits * 10^kk.
	sci := strconv.FormatFloat(n, 'e', -1, 64)
	mant, exp, _ := strings.Cut(sci, "e")
	digits := strings.Replace(mant, ".", "", 1)
	e, _ := strconv.Atoi(exp)
	kk := e + 1
	switch {
	case kk > 0 && kk <= 16:
		if len(digits) <= kk {
			buf.WriteString(digits + strings.Repeat("0", kk-len(digits)) + ".0")
			return
		}
		buf.WriteString(digits[:kk] + "." + digits[kk:])
	case kk > -5 && kk <= 0:
		buf.WriteString("0." + strings.Repeat("0", -kk) + digits)
	default:
		buf.WriteString(digits[:1])
		if len(digits) > 1 {
			buf.WriteString("." + digits[1:])
		}
		buf.WriteByte('e')
		if e >= 0 {
			buf.WriteByte('+')
		}
		buf.WriteString(strconv.Itoa(e))
	}
}

func writeJSONValue(buf *bytes.Buffer, v HostValue) {
	switch v.Kind {
	case KindBool:
		buf.WriteString(strconv.FormatBool(v.Bool))
	case KindNumber:
		switch {
		case math.IsNaN(v.Number) || math.IsInf(v.Number, 0):
			buf.WriteString("null")
		default:
			writeJSONNumber(buf, v.Number)
		}
	case KindString:
		writeJSONString(buf, v.Str)
	case KindBytes:
		buf.WriteByte('[')
		for i, b := range v.Bytes {
			if i > 0 {
				buf.WriteByte(',')
			}
			buf.WriteString(strconv.Itoa(int(b)))
		}
		buf.WriteByte(']')
	case KindArray:
		buf.WriteByte('[')
		for i, item := range v.Array {
			if i > 0 {
				buf.WriteByte(',')
			}
			writeJSONValue(buf, item)
		}
		buf.WriteByte(']')
	case KindObject:
		buf.WriteByte('{')
		// Deduplicate keys keeping the last value while preserving first-seen order.
		seen := make(map[string]int, len(v.Object))
		ordered := make([]HostField, 0, len(v.Object))
		for _, field := range v.Object {
			if idx, ok := seen[field.Key]; ok {
				ordered[idx].Value = field.Value
			} else {
				seen[field.Key] = len(ordered)
				ordered = append(ordered, field)
			}
		}
		first := true
		for _, field := range ordered {
			if field.Value.Kind == KindUndefined {
				continue
			}
			if !first {
				buf.WriteByte(',')
			}
			first = false
			writeJSONString(buf, field.Key)
			buf.WriteByte(':')
			writeJSONValue(buf, field.Value)
		}
		buf.WriteByte('}')
	default:
		// Undefined, null, and non-serializable kinds all encode as null.
		buf.WriteString("null")
	}
}

// NamedHostError starts a HostError with the given error name and message.
func NamedHostError(kind, message string) *HostError {
	return &HostError{Kind: kind, Message: message}
}

// LocatedErrorValue converts e into a KindError HostValue tagged for call-site location
// attribution. Extra fields are carried in Object.
func LocatedErrorValue(e *HostError) HostValue {
	v := LocatedError(e.Kind, e.Message)
	v.Object = e.Fields
	return v
}
