package run

import (
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/aperturerobotics/isojs/compiler"
)

// ---------------------------------------------------------------------------
// Identifiers, atoms, and values
// ---------------------------------------------------------------------------

// ID indexes an object in the VM heap.
type ID uint32

// Atom identifies an interned property key; atoms up to SymLast are well-known symbols.
type Atom uint32

// StrID indexes a string in the VM's string table.
type StrID uint32

// Well-known symbols occupy the lowest atoms.
const (
	// SymIterator is the atom of Symbol.iterator.
	SymIterator Atom = iota
	// SymAsyncIterator is the atom of Symbol.asyncIterator.
	SymAsyncIterator
	// SymHasInstance is the atom of Symbol.hasInstance.
	SymHasInstance
	// SymToPrimitive is the atom of Symbol.toPrimitive.
	SymToPrimitive
	// SymToStringTag is the atom of Symbol.toStringTag.
	SymToStringTag
	// SymLast is the highest atom reserved for a well-known symbol.
	SymLast = SymToStringTag
)

// symbolDescriptions holds the description of each well-known symbol, indexed by atom.
var symbolDescriptions = [SymLast + 1]string{
	"Symbol.iterator",
	"Symbol.asyncIterator",
	"Symbol.hasInstance",
	"Symbol.toPrimitive",
	"Symbol.toStringTag",
}

// SymbolShown returns a well-known symbol as a function name shows it, e.g. "[Symbol.iterator]".
func SymbolShown(key Atom) string {
	if key > SymLast {
		return ""
	}
	return "[" + symbolDescriptions[key] + "]"
}

// ValKind discriminates the variants of Value.
type ValKind uint8

const (
	// ValUndef is the kind of undefined.
	ValUndef ValKind = iota
	// ValNull is the kind of null.
	ValNull
	// ValBool is the kind of a boolean, held in Bool.
	ValBool
	// ValNum is the kind of a number, held in Num.
	ValNum
	// ValStr is the kind of a string, held in Str.
	ValStr
	// ValSym is the kind of a symbol, held in Sym.
	ValSym
	// ValObj is the kind of an object, held in Obj.
	ValObj
	// ValUninit marks an uninitialized binding, an array hole, or a built-in accessor slot.
	ValUninit
)

// Value is a JavaScript value as the VM stores it.
type Value struct {
	// Kind says which of the other fields holds the value.
	Kind ValKind
	// Bool is the value of a ValBool.
	Bool bool
	// Num is the value of a ValNum.
	Num float64
	// Str is the string table index of a ValStr.
	Str StrID
	// Sym is the atom of a ValSym.
	Sym Atom
	// Obj is the heap index of a ValObj.
	Obj ID
}

// UndefValue returns undefined.
func UndefValue() Value { return Value{Kind: ValUndef} }

// NullValue returns null.
func NullValue() Value { return Value{Kind: ValNull} }

// UninitValue returns the uninitialized marker.
func UninitValue() Value { return Value{Kind: ValUninit} }

// BoolValue wraps a boolean.
func BoolValue(b bool) Value { return Value{Kind: ValBool, Bool: b} }

// NumValue wraps a number.
func NumValue(n float64) Value { return Value{Kind: ValNum, Num: n} }

// ObjValue wraps an object reference.
func ObjValue(id ID) Value { return Value{Kind: ValObj, Obj: id} }

// SymValue wraps a symbol atom.
func SymValue(a Atom) Value { return Value{Kind: ValSym, Sym: a} }

// AsObj returns the object id when v is an object.
func (v Value) AsObj() (ID, bool) {
	if v.Kind == ValObj {
		return v.Obj, true
	}
	return 0, false
}

// IsNullish reports whether v is undefined or null.
func (v Value) IsNullish() bool { return v.Kind == ValUndef || v.Kind == ValNull }

// PackSlot packs a value into a stack slot.
func PackSlot(v Value) Slot { return Slot{val: v} }

// IndexSlot packs a non-negative index or count into a stack slot.
func IndexSlot(i int) Slot { return Slot{val: NumValue(float64(i))} }

// SameValue reports whether a and b are the same value (NaN equals NaN, +0 differs from -0).
func SameValue(a, b Value) bool {
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case ValBool:
		return a.Bool == b.Bool
	case ValNum:
		if math.IsNaN(a.Num) && math.IsNaN(b.Num) {
			return true
		}
		return a.Num == b.Num && math.Signbit(a.Num) == math.Signbit(b.Num)
	case ValStr:
		return a.Str == b.Str
	case ValSym:
		return a.Sym == b.Sym
	case ValObj:
		return a.Obj == b.Obj
	default:
		return true
	}
}

// WithoutHoles returns items with array holes read as undefined.
func WithoutHoles(items []Value) []Value {
	out := make([]Value, len(items))
	for i, v := range items {
		if v.Kind == ValUninit {
			v = UndefValue()
		}
		out[i] = v
	}
	return out
}

// ---------------------------------------------------------------------------
// Errors
// ---------------------------------------------------------------------------

// ThrowValue wraps a thrown value as an error.
func ThrowValue(v Value) error { return &ThrowError{Value: v} }

// UnwrapVMError returns the thrown value carried by err, if any.
func UnwrapVMError(err error) (Value, bool) {
	var te *ThrowError
	if errors.As(err, &te) {
		return te.Value, true
	}
	return UndefValue(), false
}

// ErrInterrupted is reported when the host interrupts a run.
var ErrInterrupted = errors.New("The run was interrupted.")

// errNoInterpreter is returned when program code must run but no interpreter is attached.
var errNoInterpreter = errors.New("no interpreter is attached to run program code")

// ---------------------------------------------------------------------------
// Strings (atom table)
// ---------------------------------------------------------------------------

// FreshStrings returns an atom table holding only the well-known symbols.
func FreshStrings() *Strings {
	return &Strings{index: make(map[string]Atom)}
}

// ModuleStringsFromStrings snapshots the interned (non-symbol) atoms of s.
func ModuleStringsFromStrings(s *Strings) ModuleStrings {
	return ModuleStrings{Entries: append([]string(nil), s.texts...)}
}

// ---------------------------------------------------------------------------
// Bytecode program
// ---------------------------------------------------------------------------

// Op is a bytecode instruction.
type Op uint8

// Instructions referenced outside the interpreter.
const (
	// OpNop is the instruction that does nothing.
	OpNop Op = iota
	// OpReturn is the instruction that returns from the function.
	OpReturn
)

// Class flags of a FuncProto.
const (
	// ClassNone marks a function that is not a class constructor.
	ClassNone uint8 = 0
	// ClassBase marks the constructor of a class with no parent.
	ClassBase uint8 = 1
	// ClassDerived marks the constructor of a class that extends another.
	ClassDerived uint8 = 2
)

// ProgramSourceTag tags code that belongs to the main program rather than a module.
const ProgramSourceTag uint32 = 0

// IterForOf is the iteration kind of a for...of loop.
const IterForOf uint8 = 0

// EmptyProtoMeta returns metadata with no recorded positions.
func EmptyProtoMeta() ProtoMeta { return ProtoMeta{} }

// CompilerFunc parses and compiles code into atoms; module selects synchronous-module mode.
type CompilerFunc func(code string, typescript bool, atoms *Strings, module bool) (*Program, *CompileError)

// DefaultCompiler is the compiler used when a runtime installs none. It validates the program's
// delimiters and produces an entry function that returns undefined.
var DefaultCompiler CompilerFunc = delimiterCompile

// delimiterCompile checks bracket structure, strings, and comments, reporting the first error.
func delimiterCompile(code string, _ bool, _ *Strings, module bool) (*Program, *CompileError) {
	if off, msg, bad := scanDelimiters(code, nil); bad {
		o := uint32(off)
		return nil, &CompileError{Kind: DiagParseError, Message: "SyntaxError: " + msg, Offset: &o}
	}
	entry := &FuncProto{Code: []Op{OpReturn}, Meta: EmptyProtoMeta(), IsProgram: true, IsModuleEntry: module}
	return &Program{Protos: []*FuncProto{entry}, Source: code}, nil
}

// NestingBound bounds the syntactic nesting depth of code by its deepest delimiter nesting.
func NestingBound(code string, _ bool) int {
	deepest := 0
	scanDelimiters(code, func(depth int) {
		if depth > deepest {
			deepest = depth
		}
	})
	return deepest + 1
}

// scanDelimiters walks code tracking bracket depth, skipping strings and comments. It returns the
// byte offset and message of the first structural error.
func scanDelimiters(code string, onDepth func(int)) (int, string, bool) {
	// Track the open brackets and the last significant character while scanning.
	var open []byte
	closes := map[byte]byte{')': '(', ']': '[', '}': '{'}
	lastSignificant := byte(0)
	for i := 0; i < len(code); i++ {
		c := code[i]
		switch {
		case c == '/' && i+1 < len(code) && code[i+1] == '/':
			for i < len(code) && code[i] != '\n' {
				i++
			}
			continue
		case c == '/' && i+1 < len(code) && code[i+1] == '*':
			end := strings.Index(code[i+2:], "*/")
			if end < 0 {
				return i, "Unterminated comment", true
			}
			i += end + 3
			continue
		case c == '"' || c == '\'' || c == '`':
			j := i + 1
			for j < len(code) && code[j] != c {
				if code[j] == '\\' {
					j++
				} else if code[j] == '\n' && c != '`' {
					break
				}
				j++
			}
			if j >= len(code) || code[j] != c {
				return i, "Invalid or unexpected token", true
			}
			i = j
		case c == '(' || c == '[' || c == '{':
			open = append(open, c)
			if onDepth != nil {
				onDepth(len(open))
			}
		case c == ')' || c == ']' || c == '}':
			if len(open) == 0 || open[len(open)-1] != closes[c] || (c == ')' && lastSignificant == '=') {
				return i, fmt.Sprintf("Unexpected token '%c'", c), true
			}
			open = open[:len(open)-1]
		}
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
			lastSignificant = c
		}
	}
	if len(open) > 0 {
		return len(code), "Unexpected end of input", true
	}
	return 0, "", false
}

// ---------------------------------------------------------------------------
// Diagnostics, host strings, and data
// ---------------------------------------------------------------------------

// DiagnosticKind classifies a failure or warning.
type DiagnosticKind uint8

const (
	// DiagParseError means the source failed to parse.
	DiagParseError DiagnosticKind = iota
	// DiagUnsupportedSyntax means the source uses syntax the runtime does not
	// support.
	DiagUnsupportedSyntax
	// DiagExecutionFailure means the program failed while running.
	DiagExecutionFailure
	// DiagInvalidDataValue means a value could not be converted to host data.
	DiagInvalidDataValue
	// DiagTimeout means the run timed out.
	DiagTimeout
	// DiagMemoryLimit means the run hit its memory limit.
	DiagMemoryLimit
	// DiagTruncated means a result or the logs were truncated.
	DiagTruncated
)

// Name returns the kind's wire name.
func (k DiagnosticKind) Name() string {
	switch k {
	case DiagParseError:
		return "ParseError"
	case DiagUnsupportedSyntax:
		return "UnsupportedSyntax"
	case DiagExecutionFailure:
		return "ExecutionFailure"
	case DiagInvalidDataValue:
		return "InvalidDataValue"
	case DiagTimeout:
		return "Timeout"
	case DiagMemoryLimit:
		return "MemoryLimit"
	default:
		return "Truncated"
	}
}

// HostString is text crossing the host boundary; it may carry unpaired surrogates from a run.
type HostString string

// HostStringFromRunText converts a run's text into a host string, keeping unpaired surrogates.
func HostStringFromRunText(s string) HostString { return HostString(s) }

// ToRunText returns the string as a run's text.
func (h HostString) ToRunText() string { return string(h) }

// ToStringLossy returns valid UTF-8, each unpaired surrogate or invalid byte becoming U+FFFD.
func (h HostString) ToStringLossy() string {
	// Valid UTF-8 passes through unchanged.
	s := string(h)
	if utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size <= 1 {
			// An encoded surrogate is three bytes: ED A0..BF xx.
			if s[i] == 0xED && i+2 < len(s) && s[i+1] >= 0xA0 && s[i+1] <= 0xBF {
				size = 3
			} else {
				size = 1
			}
			b.WriteRune(utf8.RuneError)
		} else {
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return b.String()
}

// DataKind discriminates the variants of Data.
type DataKind uint8

const (
	// DataNull is the kind of null.
	DataNull DataKind = iota
	// DataBool is the kind of a boolean, held in Bool.
	DataBool
	// DataNumber is the kind of a number, held in Number.
	DataNumber
	// DataString is the kind of a string, held in Str.
	DataString
	// DataArray is the kind of an array, held in Items.
	DataArray
	// DataObject is the kind of an object, held in Fields.
	DataObject
)

// NullData returns null data.
func NullData() Data { return Data{Kind: DataNull} }

// BoolData wraps a boolean.
func BoolData(b bool) Data { return Data{Kind: DataBool, Bool: b} }

// NumberData wraps a number.
func NumberData(n float64) Data { return Data{Kind: DataNumber, Number: n} }

// StringData wraps a string.
func StringData(s HostString) Data { return Data{Kind: DataString, Str: s} }

// ArrayData wraps a list of items.
func ArrayData(items []Data) Data { return Data{Kind: DataArray, Items: items} }

// ObjectData wraps an ordered list of fields.
func ObjectData(fields []DataField) Data { return Data{Kind: DataObject, Fields: fields} }

// writeJSONString writes s as a JSON string literal.
func writeJSONString(b *strings.Builder, s string) {
	const hex = "0123456789abcdef"
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString("\\n")
		case r == '\r':
			b.WriteString("\\r")
		case r == '\t':
			b.WriteString("\\t")
		case r < 0x20:
			b.WriteString("\\u00")
			b.WriteByte(hex[r>>4])
			b.WriteByte(hex[r&0xF])
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
}

// NumberToString formats a number as JavaScript's Number.prototype.toString does.
func NumberToString(n float64) string {
	// Format NaN, the infinities and zero by name.
	switch {
	case math.IsNaN(n):
		return "NaN"
	case math.IsInf(n, 1):
		return "Infinity"
	case math.IsInf(n, -1):
		return "-Infinity"
	case n == 0:
		return "0"
	}
	const exponentThreshold = 1e21
	const smallThreshold = 1e-6
	abs := math.Abs(n)
	if abs >= exponentThreshold || abs < smallThreshold {
		s := strconv.FormatFloat(n, 'e', -1, 64)
		mantissa, exp, _ := strings.Cut(s, "e")
		sign := exp[0]
		digits := strings.TrimLeft(exp[1:], "0")
		return mantissa + "e" + string(sign) + digits
	}
	return strconv.FormatFloat(n, 'f', -1, 64)
}

// utf16Len returns the length of s in UTF-16 code units.
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += len(utf16.Encode([]rune{r}))
	}
	return n
}

// maxStringUnits is the longest string a run may build, in UTF-16 code units.
const maxStringUnits = (1 << 29) - 24

// textTooLong reports whether text exceeds the longest string a run may build.
func textTooLong(text string) bool {
	return len(text) > maxStringUnits && utf16Len(text) > maxStringUnits
}

// ---------------------------------------------------------------------------
// Outcome, limits, runtime configuration
// ---------------------------------------------------------------------------

// DefaultMaxSourceBytes is the source size limit when Limits sets none: the
// compiler's single default.
const DefaultMaxSourceBytes = compiler.DefaultMaxSourceBytes

// RunHook replaces the default driver of a started run.
type RunHook func(r *Running) (Outcome, error)

// ---------------------------------------------------------------------------
// Host context
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Snapshots
// ---------------------------------------------------------------------------

// BytecodeHash fingerprints a program's bytecode so a resume can tell it is the same program.
func BytecodeHash(p *Program) string {
	h := fnv.New64a()
	for _, pr := range p.Protos {
		code := make([]byte, len(pr.Code))
		for i, op := range pr.Code {
			code[i] = byte(op)
		}
		_, _ = h.Write(code)
		_, _ = fmt.Fprintf(h, "|%d,%d,%d,%d,%d|", pr.Name, pr.NParams, pr.NLocals, pr.Class, pr.SourceTag)
	}
	_, _ = fmt.Fprintf(h, "entry=%d", p.Entry)
	return fmt.Sprintf("%016x", h.Sum64())
}

// HostsIDWith fingerprints the host globals, scope ids, and boot image a run was set up with.
func HostsIDWith(globals map[string]Value, scopeIDs []string, bootDigest *string) string {
	// Sort the global names so the fingerprint does not depend on map order.
	names := make([]string, 0, len(globals))
	for k := range globals {
		names = append(names, k)
	}
	sort.Strings(names)
	h := fnv.New64a()
	for _, n := range names {
		_, _ = fmt.Fprintf(h, "g:%s\x00", n)
	}
	for _, s := range scopeIDs {
		_, _ = fmt.Fprintf(h, "s:%s\x00", s)
	}
	if bootDigest != nil {
		_, _ = fmt.Fprintf(h, "b:%s\x00", *bootDigest)
	}
	return fmt.Sprintf("%016x", h.Sum64())
}

// ---------------------------------------------------------------------------
// Heap objects
// ---------------------------------------------------------------------------

// Property attribute flags.
const (
	// PropHidden marks a non-enumerable property.
	PropHidden uint8 = 1 << 0
	// PropReadOnly marks a non-writable data property.
	PropReadOnly uint8 = 1 << 1
	// PropSealed marks a non-configurable property.
	PropSealed uint8 = 1 << 2
	// PropAccessor marks a property whose value is an accessor pair object.
	PropAccessor uint8 = 1 << 3
	// PropPendingStack marks an error's stack whose header is not formatted yet.
	PropPendingStack uint8 = 1 << 4
	// PropFixed is non-enumerable, non-writable, and non-configurable.
	PropFixed = PropHidden | PropReadOnly | PropSealed
)

// ObjKind discriminates heap objects.
type ObjKind uint8

const (
	// KindOrdinary is a plain object.
	KindOrdinary ObjKind = iota
	// KindArray is an array, whose elements are in ArrayItems.
	KindArray
	// KindClosure is a function made from bytecode, with its payload in Closure.
	KindClosure
	// KindNative is a native function, with its payload in Native.
	KindNative
	// KindAccessorPair is an accessor pair, with its payload in Pair.
	KindAccessorPair
	// KindError is an error object.
	KindError
	// KindPromise is a promise, with its payload in Promise.
	KindPromise
	// KindGenerator is a generator, with its state in GenState.
	KindGenerator
	// KindArrayIter is an array iterator.
	KindArrayIter
	// KindMapIter is a map iterator.
	KindMapIter
	// KindStrIter is a string iterator, which walks IterText.
	KindStrIter
	// KindListIter is a list iterator.
	KindListIter
	// KindIterHelper is an iterator helper, whose steps for...of does not count.
	KindIterHelper
	// KindExoticIter is an exotic iterator, whose steps for...of counts unless it
	// steps it directly.
	KindExoticIter
	// KindArguments is an arguments object, whose elements are in ArrayItems.
	KindArguments
)

// GenState is a generator's state.
type GenState uint8

const (
	// GenSuspendedStart is a generator that has not started.
	GenSuspendedStart GenState = iota
	// GenSuspendedYield is a generator suspended at a yield.
	GenSuspendedYield
	// GenRunning is a generator that is running.
	GenRunning
	// GenCompleted is a generator that finished.
	GenCompleted
)

// NativeFunc implements a native function.
type NativeFunc func(vm *VM, call NativeArgs) (Value, error)

// PromiseState is a promise's settlement state.
type PromiseState uint8

const (
	// PromisePending means the promise has not settled.
	PromisePending PromiseState = iota
	// PromiseFulfilled means the promise fulfilled with a value.
	PromiseFulfilled
	// PromiseRejected means the promise rejected with a reason.
	PromiseRejected
)

// SlotKind discriminates an own slot's content.
type SlotKind uint8

const (
	// SlotData is an own property that holds a value.
	SlotData SlotKind = iota
	// SlotAccessor is an own property that holds an accessor pair.
	SlotAccessor
)
