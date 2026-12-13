package core

import (
	"encoding/binary"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// ModuleHooks wires the submodule setup and formatting callbacks used by core built-ins.
// DefaultModuleHooks provides self-contained defaults for all submodules.
type ModuleHooks struct {
	// ObjectSetup runs the Object module setup during VM.Setup.
	ObjectSetup func(vm *VM)
	// ArraySetup runs the Array module setup during VM.Setup.
	ArraySetup func(vm *VM)
	// StringSetup runs the String module setup during VM.Setup.
	StringSetup func(vm *VM)
	// CollectionsSetup runs the collections module setup during VM.Setup.
	CollectionsSetup func(vm *VM)
	// IteratorSetup runs the iterator module setup during VM.Setup.
	IteratorSetup func(vm *VM)
	// IteratorSetupHelpers runs the iterator helpers setup during VM.Setup.
	IteratorSetupHelpers func(vm *VM)

	// RegExpSetup installs the RegExp prototype when the LazyRegExp group loads.
	RegExpSetup func(vm *VM)
	// DateSetup installs the Date prototype when the LazyDate group loads.
	DateSetup func(vm *VM)
	// BytesSetup installs the Uint8Array and text codec prototypes when the
	// LazyBytes group loads.
	BytesSetup func(vm *VM)
	// BufferSetup installs the Buffer prototype when the LazyBytes group loads.
	BufferSetup func(vm *VM)
	// TypedSetup installs the ArrayBuffer, DataView and typed array prototypes
	// when the LazyTyped group loads.
	TypedSetup func(vm *VM)
	// SetsSetup installs the WeakMap and WeakSet prototypes when the
	// LazyCollections group loads.
	SetsSetup func(vm *VM)
	// URISetup runs the URI function setup when the LazyURI group loads.
	URISetup func(vm *VM)
	// WebSetup installs the URL, URLSearchParams and Headers prototypes when the
	// LazyWeb group loads.
	WebSetup func(vm *VM)
	// WebSetupGlobals installs the crypto global when the LazyWebGlobals group
	// loads.
	WebSetupGlobals func(vm *VM)
	// BigIntSetup installs the BigInt prototype when the LazyBigInt group loads.
	BigIntSetup func(vm *VM)
	// ObjectSetupConsole runs the console setup when the LazyConsole group loads.
	ObjectSetupConsole func(vm *VM)
	// ObjectSetupSymbols runs the Symbol setup when the LazySymbols group loads.
	ObjectSetupSymbols func(vm *VM)
	// ArraySetupFromAsync runs the Array.fromAsync setup when the LazyFromAsync
	// group loads.
	ArraySetupFromAsync func(vm *VM)

	// DateDisplay formats a date's millisecond time value for display.
	DateDisplay func(ms float64) string
	// RegExpInspect formats a RegExp object as /source/flags.
	RegExpInspect func(vm *VM, id ID) string
	// RegExpPrototypeProp answers a built-in accessor read on RegExp.prototype and
	// reports whether it did.
	RegExpPrototypeProp func(vm *VM, key Atom) (Value, bool)
	// BytesJoinNums joins the elements of a numeric bytes view with sep.
	BytesJoinNums func(vm *VM, b *BytesData, sep string) string
	// URLHref returns the href text of a URL object.
	URLHref func(vm *VM, id ID) string
	// ParamsText returns the query text of a URLSearchParams object.
	ParamsText func(vm *VM, id ID) string
	// ObjectTagOf returns the Object.prototype.toString tag name for a value.
	ObjectTagOf func(vm *VM, v Value) string
	// ObjectThisSymbolError builds the TypeError for reading the prop accessor of
	// Symbol.prototype on a non-symbol receiver.
	ObjectThisSymbolError func(vm *VM, this Value, prop string) Value
	// ObjectRestrictedError builds the TypeError for reading a restricted caller,
	// callee or arguments property.
	ObjectRestrictedError func(vm *VM) Value
}

// DefaultModuleHooks returns a complete set of default hooks for all built-in submodules.
func DefaultModuleHooks() ModuleHooks {
	return ModuleHooks{
		ObjectSetup:           noopSetup,
		ArraySetup:            noopSetup,
		StringSetup:           noopSetup,
		CollectionsSetup:      noopSetup,
		IteratorSetup:         noopSetup,
		IteratorSetupHelpers:  noopSetup,
		RegExpSetup:           defaultRegExpSetup,
		DateSetup:             defaultDateSetup,
		BytesSetup:            defaultBytesSetup,
		BufferSetup:           defaultBufferSetup,
		TypedSetup:            defaultTypedSetup,
		SetsSetup:             defaultSetsSetup,
		URISetup:              noopSetup,
		WebSetup:              defaultWebSetup,
		WebSetupGlobals:       defaultWebGlobalsSetup,
		BigIntSetup:           defaultBigIntSetup,
		ObjectSetupConsole:    noopSetup,
		ObjectSetupSymbols:    noopSetup,
		ArraySetupFromAsync:   noopSetup,
		DateDisplay:           defaultDateDisplay,
		RegExpInspect:         defaultRegExpInspect,
		RegExpPrototypeProp:   defaultRegExpPrototypeProp,
		BytesJoinNums:         defaultBytesJoinNums,
		URLHref:               defaultURLHref,
		ParamsText:            defaultParamsText,
		ObjectTagOf:           defaultObjectTagOf,
		ObjectThisSymbolError: defaultThisSymbolError,
		ObjectRestrictedError: defaultRestrictedError,
	}
}

func noopSetup(_ *VM) {}

func defaultRegExpSetup(vm *VM) {
	vm.Realm.Std.RegExp = vm.Plain(vm.Realm.ObjectProto)
}

func defaultDateSetup(vm *VM) {
	vm.Realm.Std.Date = vm.Plain(vm.Realm.ObjectProto)
}

func defaultBytesSetup(vm *VM) {
	vm.Realm.Std.Uint8 = vm.Plain(vm.Realm.ObjectProto)
	vm.Realm.Std.TextEncoder = vm.Plain(vm.Realm.ObjectProto)
	vm.Realm.Std.TextDecoder = vm.Plain(vm.Realm.ObjectProto)
}

func defaultBufferSetup(vm *VM) {
	vm.Realm.Std.Buffer = vm.Plain(vm.Realm.Std.Uint8)
}

func defaultTypedSetup(vm *VM) {
	// Allocate ArrayBuffer, DataView, and all 11 non-U8 typed array prototypes.
	vm.Realm.Std.ArrayBuffer = vm.Plain(vm.Realm.ObjectProto)
	vm.Realm.Std.DataView = vm.Plain(vm.Realm.ObjectProto)
	for i := range vm.Realm.Std.Typed {
		vm.Realm.Std.Typed[i] = vm.Plain(vm.Realm.ObjectProto)
	}
}

func defaultSetsSetup(vm *VM) {
	vm.Realm.Std.WeakMap = vm.Plain(vm.Realm.ObjectProto)
	vm.Realm.Std.WeakSet = vm.Plain(vm.Realm.ObjectProto)
}

func defaultWebSetup(vm *VM) {
	vm.Realm.Std.URL = vm.Plain(vm.Realm.ObjectProto)
	vm.Realm.Std.Params = vm.Plain(vm.Realm.ObjectProto)
	vm.Realm.Std.Headers = vm.Plain(vm.Realm.ObjectProto)
}

func defaultWebGlobalsSetup(vm *VM) {
	vm.Realm.Std.Crypto = vm.Plain(vm.Realm.ObjectProto)
}

func defaultBigIntSetup(vm *VM) {
	vm.Realm.Std.BigInt = vm.Plain(vm.Realm.ObjectProto)
}

func defaultDateDisplay(ms float64) string {
	if math.IsNaN(ms) || math.IsInf(ms, 0) {
		return "Invalid Date"
	}
	t := time.UnixMilli(int64(ms)).UTC()
	return t.Format("Mon Jan 02 2006 15:04:05 GMT+0000 (Coordinated Universal Time)")
}

func defaultRegExpInspect(vm *VM, id ID) string {
	// Format /source/flags, substituting "(?:)" for an empty pattern.
	obj := vm.Heap.Get(id)
	src := obj.RegExpSrc
	if src == "" {
		src = "(?:)"
	}
	return "/" + src + "/" + obj.RegExpFlg
}

func defaultRegExpPrototypeProp(vm *VM, key Atom) (Value, bool) {
	// RegExp.prototype reports "(?:)" for source, "" for flags, and false for individual flag getters.
	switch vm.Atoms.Text(key) {
	case "source":
		return StrValue(vm.Atoms.InternStr("(?:)")), true
	case "flags":
		return StrValue(vm.Atoms.InternStr("")), true
	case "global", "ignoreCase", "multiline", "dotAll", "unicode", "unicodeSets", "sticky", "hasIndices":
		return BoolValue(false), true
	default:
		return UndefValue(), false
	}
}

func defaultBytesJoinNums(vm *VM, b *BytesData, sep string) string {
	// Decode little-endian elements according to b.Elem and join with sep.
	raw := b.ToSlice(vm)
	var out strings.Builder
	writePart := func(i int, text string) {
		if i > 0 {
			out.WriteString(sep)
		}
		out.WriteString(text)
	}

	// Decode the elements for the element kind in b.Elem and write each one with
	// the separator.
	switch b.Elem {
	case ElemInt8:
		for i, v := range raw {
			writePart(i, strconv.Itoa(int(int8(v))))
		}
	case ElemUint8Clamped:
		for i, v := range raw {
			writePart(i, strconv.Itoa(int(v)))
		}
	case ElemInt16:
		for i := 0; i+2 <= len(raw); i += 2 {
			writePart(i/2, strconv.Itoa(int(int16(binary.LittleEndian.Uint16(raw[i:])))))
		}
	case ElemUint16:
		for i := 0; i+2 <= len(raw); i += 2 {
			writePart(i/2, strconv.Itoa(int(binary.LittleEndian.Uint16(raw[i:]))))
		}
	case ElemInt32:
		for i := 0; i+4 <= len(raw); i += 4 {
			writePart(i/4, strconv.Itoa(int(int32(binary.LittleEndian.Uint32(raw[i:])))))
		}
	case ElemUint32:
		for i := 0; i+4 <= len(raw); i += 4 {
			writePart(i/4, strconv.FormatUint(uint64(binary.LittleEndian.Uint32(raw[i:])), 10))
		}
	case ElemFloat16:
		for i := 0; i+2 <= len(raw); i += 2 {
			f := Float16ToFloat64(binary.LittleEndian.Uint16(raw[i:]))
			writePart(i/2, formatJSNumber(f))
		}
	case ElemFloat32:
		for i := 0; i+4 <= len(raw); i += 4 {
			f := float64(math.Float32frombits(binary.LittleEndian.Uint32(raw[i:])))
			writePart(i/4, formatJSNumber(f))
		}
	case ElemFloat64:
		for i := 0; i+8 <= len(raw); i += 8 {
			f := math.Float64frombits(binary.LittleEndian.Uint64(raw[i:]))
			writePart(i/8, formatJSNumber(f))
		}
	case ElemBigInt64:
		for i := 0; i+8 <= len(raw); i += 8 {
			writePart(i/8, strconv.FormatInt(int64(binary.LittleEndian.Uint64(raw[i:])), 10))
		}
	case ElemBigUint64:
		for i := 0; i+8 <= len(raw); i += 8 {
			writePart(i/8, strconv.FormatUint(binary.LittleEndian.Uint64(raw[i:]), 10))
		}
	}
	return out.String()
}

// IEEE-754 binary16 layout: 1 sign bit, 5 exponent bits, 10 fraction bits.
const (
	float16SignMask     uint16 = 0x8000
	float16ExponentMask uint16 = 0x7C00
	float16FractionMask uint16 = 0x03FF
	float16FractionBits        = 10
	float16ExponentBias        = 15
	// float16SubnormalExp is the binary exponent applied to subnormal fractions (2^-14 * 2^-10).
	float16SubnormalExp = 1 - float16ExponentBias - float16FractionBits
)

// Float16ToFloat64 decodes an IEEE-754 half-precision bit pattern, covering
// zeros, subnormals, normals, infinities, and NaN.
func Float16ToFloat64(bitsVal uint16) float64 {
	// Split the bit pattern into its sign, exponent and fraction fields.
	negative := bitsVal&float16SignMask != 0
	exponent := int((bitsVal & float16ExponentMask) >> float16FractionBits)
	fraction := bitsVal & float16FractionMask

	// Compute the magnitude for zero or subnormal, infinite or NaN, and normal
	// exponents, then apply the sign.
	var magnitude float64
	switch {
	case exponent == 0:
		// Zero (fraction == 0) or subnormal: fraction * 2^-24.
		magnitude = math.Ldexp(float64(fraction), float16SubnormalExp)
	case bitsVal&float16ExponentMask == float16ExponentMask:
		// All-ones exponent encodes Infinity (fraction == 0) or NaN.
		if fraction != 0 {
			return math.NaN()
		}
		magnitude = math.Inf(1)
	default:
		// Normal: (1 + fraction/1024) * 2^(exponent-15).
		significand := float64(fraction | (1 << float16FractionBits))
		magnitude = math.Ldexp(significand, exponent-float16ExponentBias-float16FractionBits)
	}
	if negative {
		return -magnitude
	}
	return magnitude
}

func defaultURLHref(vm *VM, id ID) string {
	return vm.Heap.Get(id).URLText
}

func defaultParamsText(vm *VM, id ID) string {
	return vm.Heap.Get(id).ParamsTxt
}

func defaultObjectTagOf(vm *VM, v Value) string {
	// Map object kinds to their standard Object.prototype.toString tag names.
	if v.Kind != KindObj {
		return "Object"
	}
	obj := vm.Heap.Get(v.ObjID)
	switch obj.Kind {
	case ObjArray:
		return "Array"
	case ObjNative, ObjClosure, ObjBound:
		return "Function"
	case ObjDate:
		return "Date"
	case ObjRegExp:
		return "RegExp"
	case ObjError:
		return "Error"
	case ObjPromise:
		return "Promise"
	case ObjGenerator:
		return "Generator"
	case ObjURL:
		return "URL"
	case ObjSearchParams:
		return "URLSearchParams"
	default:
		return "Object"
	}
}

func defaultThisSymbolError(vm *VM, this Value, prop string) Value {
	return vm.TypeError(fmt.Sprintf(
		"Symbol.prototype.%s requires that 'this' be a Symbol, got %s.",
		prop, DescribeValue(vm, this),
	))
}

func defaultRestrictedError(vm *VM) Value {
	return vm.TypeError("'caller', 'callee', and 'arguments' properties may not be accessed on strict mode functions.")
}
