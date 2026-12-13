package core

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
)

// ToInteger implements JS ToIntegerOrInfinity on a float64.
func ToInteger(n float64) float64 {
	if math.IsNaN(n) || n == 0 {
		return 0
	}
	if math.IsInf(n, 0) {
		return n
	}
	return math.Trunc(n)
}

// jsDecimalChars lists every character that may appear in a JS StrDecimalLiteral
// once the Infinity spellings have been handled separately.
const jsDecimalChars = "0123456789+-.eE"

// isJSWhitespace reports whether r is JS WhiteSpace or LineTerminator.
func isJSWhitespace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', '\u00A0', '\u1680', '\u2028', '\u2029', '\u202F', '\u205F', '\u3000', '\uFEFF', ' ':
		return true
	}
	return r >= '\u2000' && r <= '\u200A'
}

// parseRadixInteger parses an unsigned integer literal in radix, falling back to
// arbitrary precision for values beyond 64 bits. Invalid digits yield NaN.
func parseRadixInteger(digits string, radix int) float64 {
	// Parse as a uint64 when the digits fit, fall back to arbitrary precision when
	// they overflow it, and yield NaN for invalid digits.
	if u, err := strconv.ParseUint(digits, radix, 64); err == nil {
		return float64(u)
	} else if !errors.Is(err, strconv.ErrRange) {
		return math.NaN()
	}
	wide, ok := new(big.Int).SetString(digits, radix)
	if !ok {
		return math.NaN()
	}
	f, _ := new(big.Float).SetInt(wide).Float64()
	return f
}

// StrToNum implements JS string-to-number coercion.
func StrToNum(s string) float64 {
	// Trim JS whitespace; empty string coerces to 0.
	trimmed := strings.TrimFunc(s, isJSWhitespace)
	if trimmed == "" {
		return 0
	}
	switch trimmed {
	case "Infinity", "+Infinity":
		return math.Inf(1)
	case "-Infinity":
		return math.Inf(-1)
	}

	// Support 0x / 0b / 0o prefixed integers as well as standard decimal floats.
	if len(trimmed) > 2 && trimmed[0] == '0' {
		switch trimmed[1] {
		case 'x', 'X':
			return parseRadixInteger(trimmed[2:], 16)
		case 'b', 'B':
			return parseRadixInteger(trimmed[2:], 2)
		case 'o', 'O':
			return parseRadixInteger(trimmed[2:], 8)
		}
	}

	// Reject Go-only syntax (underscores, hex floats, NaN/Inf spellings) by restricting the charset.
	for _, r := range trimmed {
		if !strings.ContainsRune(jsDecimalChars, r) {
			return math.NaN()
		}
	}
	n, err := strconv.ParseFloat(trimmed, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return math.NaN()
	}

	// Out-of-range literals round to ±Infinity or ±0 as in JS.
	return n
}

// BuiltinString converts v to a string without consulting user-defined toString methods.
// Arrays join their elements, Dates/RegExps/Errors use their built-in forms, and other
// objects format as "[object Tag]".
func BuiltinString(vm *VM, v Value) (string, error) {
	// Primitives delegate directly to VM string coercion.
	if v.Kind != KindObj {
		s, err := vm.StringOf(v)
		if err != nil {
			return "", err
		}
		return vm.Text(s), nil
	}

	id := v.ObjID
	if vm.Heap.Get(id).Kind == ObjArray {
		if err := vm.Densify(id); err != nil {
			return "", err
		}
		return builtinArrayString(vm, id)
	}
	return builtinObjString(vm, id, v)
}

func builtinArrayString(vm *VM, id ID) (string, error) {
	// Snapshot elements before recursing so heap mutations cannot invalidate the slice.
	items := append([]Value(nil), vm.Heap.Get(id).Elements...)
	var out strings.Builder
	for i, item := range items {
		if i > 0 {
			out.WriteByte(',')
		}
		if item.Kind != KindUndef && item.Kind != KindNull && item.Kind != KindUninit {
			part, err := BuiltinString(vm, item)
			if err != nil {
				return "", err
			}
			out.WriteString(part)
		}
		if out.Len() > MaxStringLen {
			return "", &ThrownError{Value: vm.RangeError("Invalid string length")}
		}
	}
	return out.String(), nil
}

func builtinObjString(vm *VM, id ID, v Value) (string, error) {
	// Format built-in object kinds using their intrinsic representations.
	obj := vm.Heap.Get(id)
	switch obj.Kind {
	case ObjDate:
		return vm.Hooks.DateDisplay(obj.DateMs), nil
	case ObjRegExp:
		return vm.Hooks.RegExpInspect(vm, id), nil
	case ObjBytes:
		return builtinBytesString(vm, obj.Bytes), nil
	case ObjError:
		return builtinErrorString(vm, id), nil
	case ObjNamespace:
		return "[object Object]", nil
	case ObjURL:
		return vm.Hooks.URLHref(vm, id), nil
	case ObjSearchParams:
		return vm.Hooks.ParamsText(vm, id), nil
	default:
		return "[object " + vm.Hooks.ObjectTagOf(vm, v) + "]", nil
	}
}

func builtinBytesString(vm *VM, b *BytesData) string {
	// Handle ArrayBuffer, DataView, non-U8 typed arrays, Node Buffer, and Uint8Array.
	if b == nil {
		return "[object Object]"
	}
	switch {
	case b.Elem == ElemArrayBuffer:
		return "[object ArrayBuffer]"
	case b.Elem == ElemDataView:
		return "[object DataView]"
	case b.Elem != ElemU8:
		return vm.Hooks.BytesJoinNums(vm, b, ",")
	case b.Buffer:
		return ExternalText(string(b.ToSlice(vm)))
	}

	// Format Uint8Array bytes directly into a builder without intermediate string slices.
	raw := b.ToSlice(vm)
	var out strings.Builder
	if len(raw) > 0 {
		out.Grow(len(raw) * 3)
	}
	for i, byt := range raw {
		if i > 0 {
			out.WriteByte(',')
		}
		out.WriteString(strconv.Itoa(int(byt)))
	}
	return out.String()
}

func builtinErrorString(vm *VM, id ID) string {
	// Read name (defaulting to "Error") and message (defaulting to "") from the error object.
	name := "Error"
	if nv := vm.GetObj(id, vm.Names.Name); nv.Kind == KindStr {
		name = vm.Text(nv.Str)
	}
	message := ""
	if mv := vm.GetObj(id, vm.Names.Message); mv.Kind == KindStr {
		message = vm.Text(mv.Str)
	}

	// Join non-empty name and message with ": ".
	if message == "" {
		return name
	}
	if name == "" {
		return message
	}
	return name + ": " + message
}

// BuiltinNumber converts v to a float64 without consulting user-defined valueOf/toString methods.
func BuiltinNumber(vm *VM, v Value) (float64, error) {
	if v.Kind != KindObj {
		return vm.NumberOf(v)
	}

	// Dates yield their timestamp directly; namespaces coerce to NaN; others coerce via BuiltinString.
	obj := vm.Heap.Get(v.ObjID)
	switch obj.Kind {
	case ObjDate:
		return obj.DateMs, nil
	case ObjNamespace:
		return math.NaN(), nil
	default:
		s, err := BuiltinString(vm, v)
		if err != nil {
			return 0, err
		}
		return StrToNum(s), nil
	}
}

// BuiltinInteger applies ToInteger over BuiltinNumber.
func BuiltinInteger(vm *VM, v Value) (float64, error) {
	n, err := BuiltinNumber(vm, v)
	if err != nil {
		return 0, err
	}
	return ToInteger(n), nil
}

// DescribeValue returns a human-readable diagnostic phrase for v
// such as "a number", "an array", or "a Date".
func DescribeValue(vm *VM, v Value) string {
	// Handle primitives and special object categories directly.
	switch v.Kind {
	case KindUndef, KindUninit:
		return "undefined"
	case KindNull:
		return "null"
	case KindObj:
		switch vm.Heap.Get(v.ObjID).Kind {
		case ObjArray:
			return "an array"
		case ObjNamespace:
			return "a namespace reference"
		case ObjClosure, ObjNative, ObjBound:
			return "a function"
		case ObjPromise:
			return "an un-awaited Promise"
		case ObjGenerator:
			return "a generator"
		case ObjArrayIter, ObjMapIter, ObjStrIter, ObjListIter:
			return "an iterator"
		}
	default:
		return "a " + vm.TypeOf(v)
	}

	// Format remaining objects using their class tag with an appropriate article.
	tag := vm.Hooks.ObjectTagOf(vm, v)
	if tag == "Object" {
		return "a data object"
	}
	article := "a"
	if len(tag) > 0 {
		switch tag[0] {
		case 'A', 'E', 'I', 'O':
			article = "an"
		}
	}
	return article + " " + tag
}

// Incompatible constructs a TypeError for a method called on an incompatible receiver.
func Incompatible(vm *VM, method string, this Value) Value {
	d := DescribeValue(vm, this)
	return vm.TypeError(fmt.Sprintf("%s called on incompatible receiver %s.", method, d))
}

// RequireCallback validates that f is an admissible callback for name.
func RequireCallback(vm *VM, f Value, name string) (Value, error) {
	// Admit supported callbacks immediately.
	if SupportedCallback(vm, f) {
		return f, nil
	}

	// Distinguish unsupported callables from non-function values.
	if vm.TypeOf(f) == "function" {
		return UndefValue(), &ThrownError{
			Value: UnsupportedCallable(vm, name, "callback", "(value) => fn(value)"),
		}
	}
	return UndefValue(), &ThrownError{Value: vm.TypeError(name + " expects a function callback.")}
}

// SupportedCallback reports whether callback sites admit f:
// any callable except namespace references and native functions marked NotCallback.
func SupportedCallback(vm *VM, f Value) bool {
	if f.Kind != KindObj {
		return false
	}
	o := vm.Heap.Get(f.ObjID)
	switch o.Kind {
	case ObjNamespace:
		return false
	case ObjNative:
		return o.Flags&NotCallback == 0
	default:
		return o.IsCallable()
	}
}

// UnsupportedCallable constructs a TypeError advising how to wrap an unsupported callable.
func UnsupportedCallable(vm *VM, name, role, example string) Value {
	return vm.TypeError(fmt.Sprintf(
		"%s cannot use this callable as a %s; wrap it in an arrow function, e.g. %s.",
		name, role, example,
	))
}
