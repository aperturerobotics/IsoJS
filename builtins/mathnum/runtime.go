package builtins

import (
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

// Engine limits and well-known symbol keys.
const (
	DefaultMaxStringLen = 1 << 28
	DefaultMaxArrayLen  = 1 << 24
	DefaultRNGSeed      = 0x853c49e6748fea9b

	SymIterator     = "Symbol.iterator"
	SubSumPrecise   = 1
	ForOfSlotOffset = 0
)

// ValueKind discriminates the runtime type of a Value.
type ValueKind uint8

const (
	KindUndef ValueKind = iota
	KindNull
	KindBool
	KindNum
	KindStr
	KindBig
	KindObj
	KindUninit
)

// ObjectID indexes an object in VM.Heap.
type ObjectID uint32

// Value represents a JavaScript runtime value.
type Value struct {
	Kind ValueKind
	Bool bool
	Num  float64
	Str  StrID
	Big  *big.Int
	Obj  ObjectID
}

// UndefValue returns the JavaScript undefined value.
func UndefValue() Value { return Value{Kind: KindUndef} }

// NullValue returns the JavaScript null value.
func NullValue() Value { return Value{Kind: KindNull} }

// UninitValue returns the sentinel value indicating a "new" constructor invocation.
func UninitValue() Value { return Value{Kind: KindUninit} }

// BoolValue returns a boolean Value.
func BoolValue(b bool) Value { return Value{Kind: KindBool, Bool: b} }

// NumValue returns a numeric Value.
func NumValue(n float64) Value { return Value{Kind: KindNum, Num: n} }

// StrValue returns a string Value referencing id.
func StrValue(id StrID) Value { return Value{Kind: KindStr, Str: id} }

// BigValue returns a BigInt Value.
func BigValue(b *big.Int) Value { return Value{Kind: KindBig, Big: b} }

// ObjValue returns an object Value referencing id.
func ObjValue(id ObjectID) Value { return Value{Kind: KindObj, Obj: id} }

// IsNullish reports whether v is null or undefined.
func (v Value) IsNullish() bool {
	return v.Kind == KindUndef || v.Kind == KindNull
}

// Hint specifies the preferred primitive type during ToPrimitive conversion.
type Hint uint8

const (
	HintDefault Hint = iota
	HintString
	HintNumber
)

// FastMath tags built-in methods eligible for inline VM fast paths.
type FastMath uint8

const (
	FastMathNone FastMath = iota
	FastMathGeneratorNext
	FastMathStrCharCodeAt
	FastMathFloor
	FastMathCeil
	FastMathTrunc
	FastMathRound
	FastMathAbs
	FastMathSqrt
	FastMathSin
	FastMathCos
	FastMathLog
	FastMathFround
	FastMathMin
	FastMathMax
	FastMathImul
)

// NativeFn is the signature of a built-in JavaScript function.
type NativeFn func(vm *VM, this Value, args []Value, callee ObjectID) (Value, error)

// MethodDef binds a method name, arity, and native implementation.
type MethodDef struct {
	Name   string
	Length int
	Fn     NativeFn
}

// JSError represents a thrown JavaScript error with its error constructor name and message.
type JSError struct {
	Kind    string
	Message string
}

// Error implements the error interface.
func (e *JSError) Error() string {
	return e.Kind + ": " + e.Message
}

// ObjectKind discriminates the internal storage of a heap Object.
type ObjectKind uint8

const (
	ObjPlain ObjectKind = iota
	ObjArray
	ObjNative
	ObjRegExp
	ObjNamespace
	ObjPromise
	ObjFunction
	ObjIterator
)

// Object is a heap-allocated JavaScript object.
type Object struct {
	ID            ObjectID
	Kind          ObjectKind
	Name          string
	Length        int
	Fn            NativeFn
	Fast          FastMath
	Proto         ObjectID
	Props         map[string]Value
	Hidden        map[string]Value
	Getters       map[string]func(vm *VM) (Value, error)
	Items         []Value
	RegExpPat     string
	RegExpFlag    string
	RegExp        *regexp.Regexp
	ToPrim        func(vm *VM, hint Hint) (Value, error)
	Callback      func(vm *VM, args []Value) (Value, error)
	UnsupportedFn bool
	IterItems     []Value
	IterIndex     int
}

// RandomProvider supplies host-backed random numbers in [0, 1).
type RandomProvider interface {
	NextFloat64() (float64, error)
}

// HostHooks holds optional host-provided capabilities.
type HostHooks struct {
	Random RandomProvider
}

// Usage represents Intl.Collator usage option.
type Usage uint8

const (
	UsageSort Usage = iota
	UsageSearch
)

// CaseFirst represents Intl.Collator caseFirst option.
type CaseFirst uint8

const (
	CaseFirstUpper CaseFirst = iota
	CaseFirstLower
	CaseFirstFalse
)

// Sensitivity represents Intl.Collator sensitivity option.
type Sensitivity uint8

const (
	SensitivityBase Sensitivity = iota
	SensitivityAccent
	SensitivityCase
	SensitivityVariant
)

// CollatorOptions holds validated options for String.prototype.localeCompare.
type CollatorOptions struct {
	Usage             Usage
	Collation         *string
	Numeric           *bool
	CaseFirst         *CaseFirst
	Sensitivity       *Sensitivity
	IgnorePunctuation bool
}

// LocaleProvider implements host-backed collation and locale number formatting.
type LocaleProvider interface {
	Compare(a, b string, tags []string, opts *CollatorOptions) (int, error)
	FormatNumber(x float64, args []Value) (string, error)
}

// NativeOp identifies a resumable native frame operation.
type NativeOp uint8

const (
	NativeOpReplaceWith NativeOp = iota + 1
	NativeOpCallbacks
)

// FrameInputKind discriminates the input delivered to a resumable native frame.
type FrameInputKind uint8

const (
	InputStart FrameInputKind = iota
	InputReturned
	InputThrew
	InputFinished
)

// FrameInput is the event passed into a native frame step.
type FrameInput struct {
	Kind  FrameInputKind
	Value Value
	Err   error
}

// StepKind discriminates the result of a native frame step.
type StepKind uint8

const (
	StepCall StepKind = iota
	StepDone
)

// StepResult is returned by a resumable native frame step.
type StepResult struct {
	Kind      StepKind
	Value     Value
	Callee    Value
	Args      []Value
	ConvHint  Hint
	ConvValue Value
	IsConvert bool
}

// NativeFrame stores the slot state of an active resumable native operation.
type NativeFrame struct {
	Op     NativeOp
	Sub    int
	Callee ObjectID
	This   Value
	Slots  []Value
}

// Get returns the slot at idx.
func (f *NativeFrame) Get(idx int) Value {
	if idx < 0 || idx >= len(f.Slots) {
		return UndefValue()
	}
	return f.Slots[idx]
}

// Set writes v into slot idx.
func (f *NativeFrame) Set(idx int, v Value) {
	if idx >= 0 && idx < len(f.Slots) {
		f.Slots[idx] = v
	}
}

// Index returns the integer value stored in slot idx.
func (f *NativeFrame) Index(idx int) int {
	v := f.Get(idx)
	if v.Kind == KindNum {
		return int(v.Num)
	}
	return 0
}

// SetIndex stores an integer into slot idx.
func (f *NativeFrame) SetIndex(idx int, n int) {
	f.Set(idx, NumValue(float64(n)))
}

// ForOfFlow controls iteration in a ForOf handler.
type ForOfFlow uint8

const (
	FlowNext ForOfFlow = iota
	FlowBreak
)

// ForOfHandler receives items from a resumable for-of native loop.
type ForOfHandler interface {
	Item(vm *VM, fr *NativeFrame, x Value) (ForOfFlow, error)
	Finish(vm *VM, fr *NativeFrame) (Value, error)
}

// Realm holds the built-in prototypes and standard objects for a VM.
type Realm struct {
	StringProto ObjectID
	NumberProto ObjectID
	MathObj     ObjectID
}

// VM is the execution environment for String, Number, and Math builtins.
type VM struct {
	Atoms            *StringTable
	Heap             []*Object
	Globals          map[string]Value
	Realm            Realm
	RNG              uint64
	Host             HostHooks
	Locale           LocaleProvider
	MaxStringLen     int
	MaxArrayLen      int
	Stack            []Value
	Frames           []*NativeFrame
	FuelNativeCalls  int
	FuelSteps        int
	FuelMethodCalls  int
	BytecodeBuiltins int
}

// NewVM constructs a VM with initialized string table, prototypes, and defaults.
func NewVM() *VM {
	// Allocate table, heap sentinel, and standard prototypes.
	vm := &VM{
		Atoms:        NewStringTable(),
		Globals:      make(map[string]Value),
		RNG:          DefaultRNGSeed,
		MaxStringLen: DefaultMaxStringLen,
		MaxArrayLen:  DefaultMaxArrayLen,
	}

	// Reserve index 0 as a sentinel object.
	vm.Heap = append(vm.Heap, &Object{ID: 0, Kind: ObjPlain, Props: make(map[string]Value), Hidden: make(map[string]Value)})
	vm.Realm.StringProto = vm.NewObject()
	vm.Realm.NumberProto = vm.NewObject()
	return vm
}

func (vm *VM) allocObj(obj *Object) ObjectID {
	// Ensure property maps are initialized and append obj to the heap.
	if obj.Props == nil {
		obj.Props = make(map[string]Value)
	}
	if obj.Hidden == nil {
		obj.Hidden = make(map[string]Value)
	}
	id := ObjectID(len(vm.Heap))
	obj.ID = id
	vm.Heap = append(vm.Heap, obj)
	return id
}

// NewObject allocates a plain object on the heap.
func (vm *VM) NewObject() ObjectID {
	return vm.allocObj(&Object{Kind: ObjPlain})
}

// NewArray allocates an array object on the heap.
func (vm *VM) NewArray(items []Value) Value {
	// Copy items into a newly allocated array object.
	copied := make([]Value, len(items))
	copy(copied, items)
	id := vm.allocObj(&Object{Kind: ObjArray, Items: copied})
	return ObjValue(id)
}

// NewRegExp allocates a RegExp object on the heap.
func (vm *VM) NewRegExp(pattern, flags string) (Value, error) {
	// Translate JS regex flags into Go RE2 inline flags.
	expr := pattern
	if strings.Contains(flags, "i") {
		expr = "(?i)" + expr
	}
	if strings.Contains(flags, "m") {
		expr = "(?m)" + expr
	}
	if strings.Contains(flags, "s") {
		expr = "(?s)" + expr
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return UndefValue(), vm.Error("Invalid regular expression: " + err.Error())
	}
	id := vm.allocObj(&Object{
		Kind:       ObjRegExp,
		RegExpPat:  pattern,
		RegExpFlag: flags,
		RegExp:     re,
	})
	return ObjValue(id), nil
}

// NewCallback allocates a callable function object on the heap.
func (vm *VM) NewCallback(fn func(vm *VM, args []Value) (Value, error)) Value {
	id := vm.allocObj(&Object{
		Kind:     ObjFunction,
		Callback: fn,
	})
	return ObjValue(id)
}

// NewNamespace allocates a module namespace object (opaque operand).
func (vm *VM) NewNamespace() Value {
	return ObjValue(vm.allocObj(&Object{Kind: ObjNamespace}))
}

// NewPromise allocates a Promise object (opaque operand).
func (vm *VM) NewPromise() Value {
	return ObjValue(vm.allocObj(&Object{Kind: ObjPromise}))
}

// Ctor creates a built-in constructor, links its prototype, and registers it globally.
func (vm *VM) Ctor(name string, length int, fn NativeFn, proto ObjectID, _ Value) ObjectID {
	// Allocate constructor object and wire prototype/constructor links.
	id := vm.allocObj(&Object{
		Kind:   ObjNative,
		Name:   name,
		Length: length,
		Fn:     fn,
		Proto:  proto,
	})
	vm.Heap[id].Props["prototype"] = ObjValue(proto)
	vm.Heap[proto].Props["constructor"] = ObjValue(id)
	vm.Globals[name] = ObjValue(id)
	return id
}

// NativeFnObj allocates a native function object.
func (vm *VM) NativeFnObj(name string, length int, fn NativeFn) Value {
	id := vm.allocObj(&Object{
		Kind:   ObjNative,
		Name:   name,
		Length: length,
		Fn:     fn,
	})
	return ObjValue(id)
}

// Methods defines a slice of native methods on target.
func (vm *VM) Methods(target ObjectID, defs []MethodDef) {
	for _, d := range defs {
		fnVal := vm.NativeFnObj(d.Name, d.Length, d.Fn)
		vm.Heap[target].Props[d.Name] = fnVal
	}
}

// FastMethod defines a native method with an associated FastMath tag on target.
func (vm *VM) FastMethod(target ObjectID, name string, length int, fn NativeFn, fast FastMath) {
	id := vm.allocObj(&Object{
		Kind:   ObjNative,
		Name:   name,
		Length: length,
		Fn:     fn,
		Fast:   fast,
	})
	vm.Heap[target].Props[name] = ObjValue(id)
}

// Constant defines a named constant property on target.
func (vm *VM) Constant(target ObjectID, name string, v Value) {
	vm.Heap[target].Props[name] = v
}

// DefineHidden defines a symbol or hidden property on target.
func (vm *VM) DefineHidden(target ObjectID, key string, v Value) {
	vm.Heap[target].Hidden[key] = v
}

// Global registers a global binding.
func (vm *VM) Global(name string, v Value) {
	vm.Globals[name] = v
}

// CallMethod invokes a named method on an object or prototype by name.
func (vm *VM) CallMethod(target ObjectID, name string, this Value, args ...Value) (Value, error) {
	// Look up the method on target and invoke its native function.
	fnVal, ok := vm.Heap[target].Props[name]
	if !ok || fnVal.Kind != KindObj {
		return UndefValue(), vm.TypeError("method not found: " + name)
	}
	obj := vm.Heap[fnVal.Obj]
	if obj.Fn == nil {
		return UndefValue(), vm.TypeError("property is not callable: " + name)
	}
	return obj.Fn(vm, this, args, fnVal.Obj)
}

// StaticStr interns and returns a string Value.
func (vm *VM) StaticStr(s string) Value {
	return StrValue(vm.Atoms.InternStatic(s))
}

// CharStr returns a single UTF-16 code unit string Value.
func (vm *VM) CharStr(c uint16) Value {
	return StrValue(vm.Atoms.AllocUnits([]uint16{c}))
}

// StringVal allocates a valid UTF-8 string Value.
func (vm *VM) StringVal(s string) Value {
	return StrValue(vm.Atoms.Alloc(s))
}

// Text returns the UTF-8 text of StrID id.
func (vm *VM) Text(id StrID) string {
	return vm.Atoms.Text(id)
}

// ConcatStrs concatenates multiple StrIDs into a single string Value.
func (vm *VM) ConcatStrs(ids ...StrID) Value {
	// Use UTF-16 concatenation if any operand contains lone surrogates.
	hasWTF := false
	for _, id := range ids {
		if vm.Atoms.IsWTF(id) {
			hasWTF = true
			break
		}
	}
	if hasWTF {
		var units []uint16
		for _, id := range ids {
			units = append(units, vm.Atoms.SRef(id).UTF16()...)
		}
		return StrValue(vm.Atoms.AllocUnits(units))
	}
	var b strings.Builder
	for _, id := range ids {
		b.WriteString(vm.Atoms.Text(id))
	}
	return vm.StringVal(b.String())
}

// TypeError constructs a TypeError JSError.
func (vm *VM) TypeError(msg string) error {
	return &JSError{Kind: "TypeError", Message: msg}
}

// RangeError constructs a RangeError JSError.
func (vm *VM) RangeError(msg string) error {
	return &JSError{Kind: "RangeError", Message: msg}
}

// InvalidDataError constructs a TypeError for non-data operands.
func (vm *VM) InvalidDataError(msg string) error {
	return &JSError{Kind: "TypeError", Message: msg}
}

// Error constructs a generic Error JSError.
func (vm *VM) Error(msg string) error {
	return &JSError{Kind: "Error", Message: msg}
}

// NotIterableError constructs a TypeError for non-iterable values.
func (vm *VM) NotIterableError(_ Value) error {
	return vm.TypeError("value is not iterable")
}

// UnsupportedCallableError constructs a TypeError for disallowed callback kinds.
func (vm *VM) UnsupportedCallableError(method, role, hint string) error {
	return vm.TypeError(fmt.Sprintf("%s %s callback is not supported; pass %s.", method, role, hint))
}

// IsNamespace reports whether object id is a module namespace object.
func (vm *VM) IsNamespace(id ObjectID) bool {
	return int(id) < len(vm.Heap) && vm.Heap[id].Kind == ObjNamespace
}

// IsOpaqueOperand reports whether v is a Promise or Namespace (not a plain data value).
func (vm *VM) IsOpaqueOperand(v Value) bool {
	if v.Kind != KindObj || int(v.Obj) >= len(vm.Heap) {
		return false
	}
	k := vm.Heap[v.Obj].Kind
	return k == ObjPromise || k == ObjNamespace
}

// TypeOf returns the JavaScript typeof string for v.
func (vm *VM) TypeOf(v Value) string {
	switch v.Kind {
	case KindUndef, KindUninit:
		return "undefined"
	case KindNull:
		return "object"
	case KindBool:
		return "boolean"
	case KindNum:
		return "number"
	case KindStr:
		return "string"
	case KindBig:
		return "bigint"
	case KindObj:
		if int(v.Obj) < len(vm.Heap) {
			k := vm.Heap[v.Obj].Kind
			if k == ObjNative || k == ObjFunction {
				return "function"
			}
		}
		return "object"
	default:
		return "undefined"
	}
}

// SupportedCallback reports whether v is a callable function accepted by String.replace.
func (vm *VM) SupportedCallback(v Value) bool {
	if v.Kind != KindObj || int(v.Obj) >= len(vm.Heap) {
		return false
	}
	obj := vm.Heap[v.Obj]
	return (obj.Kind == ObjFunction || obj.Kind == ObjNative) && !obj.UnsupportedFn
}

// Truthy returns the ECMA-262 ToBoolean result for v.
func (vm *VM) Truthy(v Value) bool {
	switch v.Kind {
	case KindUndef, KindNull, KindUninit:
		return false
	case KindBool:
		return v.Bool
	case KindNum:
		return v.Num != 0 && !math.IsNaN(v.Num)
	case KindStr:
		return vm.Atoms.SRef(v.Str).Len16() > 0
	case KindBig:
		return v.Big != nil && v.Big.Sign() != 0
	case KindObj:
		return true
	default:
		return false
	}
}

// StringOf converts a primitive or object Value to a StrID per ToString.
func (vm *VM) StringOf(v Value) (StrID, error) {
	// Convert each ValueKind according to ECMA-262 ToString.
	switch v.Kind {
	case KindStr:
		return v.Str, nil
	case KindUndef, KindUninit:
		return vm.Atoms.InternStatic("undefined"), nil
	case KindNull:
		return vm.Atoms.InternStatic("null"), nil
	case KindBool:
		if v.Bool {
			return vm.Atoms.InternStatic("true"), nil
		}
		return vm.Atoms.InternStatic("false"), nil
	case KindNum:
		return vm.Atoms.Alloc(NumToString(v.Num)), nil
	case KindBig:
		if v.Big == nil {
			return vm.Atoms.InternStatic("0"), nil
		}
		return vm.Atoms.Alloc(v.Big.String()), nil
	case KindObj:
		obj := vm.Heap[v.Obj]
		if obj.ToPrim != nil {
			prim, err := obj.ToPrim(vm, HintString)
			if err != nil {
				return 0, err
			}
			if prim.Kind != KindObj {
				return vm.StringOf(prim)
			}
		}
		return vm.Atoms.InternStatic("[object Object]"), nil
	default:
		return vm.Atoms.InternStatic(""), nil
	}
}

// NumberOf converts a Value to float64 per ToNumber.
func (vm *VM) NumberOf(v Value) (float64, error) {
	// Convert each ValueKind according to ECMA-262 ToNumber.
	switch v.Kind {
	case KindNum:
		return v.Num, nil
	case KindUndef, KindUninit:
		return math.NaN(), nil
	case KindNull:
		return 0, nil
	case KindBool:
		if v.Bool {
			return 1, nil
		}
		return 0, nil
	case KindStr:
		return stringToNumber(vm.Atoms.Text(v.Str)), nil
	case KindBig:
		return 0, vm.TypeError("Cannot convert a BigInt value to a number")
	case KindObj:
		obj := vm.Heap[v.Obj]
		if obj.ToPrim != nil {
			prim, err := obj.ToPrim(vm, HintNumber)
			if err != nil {
				return 0, err
			}
			if prim.Kind != KindObj {
				return vm.NumberOf(prim)
			}
		}
		return math.NaN(), nil
	default:
		return math.NaN(), nil
	}
}

func stringToNumber(s string) float64 {
	// Trim JS whitespace and parse signed Infinity, radix prefixes, or decimal float.
	s = strings.TrimFunc(s, IsJSWhitespace)
	if s == "" {
		return 0
	}
	switch s {
	case "Infinity", "+Infinity":
		return math.Inf(1)
	case "-Infinity":
		return math.Inf(-1)
	}
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		n, err := strconv.ParseUint(s[2:], 16, 64)
		if err != nil {
			return math.NaN()
		}
		return float64(n)
	}
	if strings.HasPrefix(s, "0b") || strings.HasPrefix(s, "0B") {
		n, err := strconv.ParseUint(s[2:], 2, 64)
		if err != nil {
			return math.NaN()
		}
		return float64(n)
	}
	if strings.HasPrefix(s, "0o") || strings.HasPrefix(s, "0O") {
		n, err := strconv.ParseUint(s[2:], 8, 64)
		if err != nil {
			return math.NaN()
		}
		return float64(n)
	}

	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return math.NaN()
	}
	return f
}

// BuiltinNumber converts v to a number without consulting user methods on objects.
func (vm *VM) BuiltinNumber(v Value) (float64, error) {
	if v.Kind == KindObj {
		return math.NaN(), nil
	}
	return vm.NumberOf(v)
}

// BuiltinString converts v to a string without consulting user methods on objects.
func (vm *VM) BuiltinString(v Value) (string, error) {
	// Skip object ToPrimitive hooks; format plain objects generically.
	if v.Kind == KindObj {
		return "[object Object]", nil
	}
	id, err := vm.StringOf(v)
	if err != nil {
		return "", err
	}
	return vm.Text(id), nil
}

// GetObj reads a named property from object id, invoking getters when present.
func (vm *VM) GetObj(id ObjectID, key string) (Value, error) {
	// Check array length, custom getters, and plain properties.
	obj := vm.Heap[id]
	if obj.Kind == ObjArray && key == "length" {
		return NumValue(float64(len(obj.Items))), nil
	}
	if obj.Getters != nil {
		if getter, ok := obj.Getters[key]; ok {
			return getter(vm)
		}
	}
	if v, ok := obj.Props[key]; ok {
		return v, nil
	}
	return UndefValue(), nil
}

// GetProp reads a named property from a Value.
func (vm *VM) GetProp(v Value, key string) (Value, error) {
	if v.Kind != KindObj {
		return UndefValue(), nil
	}
	return vm.GetObj(v.Obj, key)
}

// GetElem reads an indexed element from an object Value.
func (vm *VM) GetElem(v Value, idx Value) (Value, error) {
	// Read directly from array items or fall back to stringified property key.
	if v.Kind != KindObj {
		return UndefValue(), nil
	}
	obj := vm.Heap[v.Obj]
	if obj.Kind == ObjArray && idx.Kind == KindNum {
		i := int(idx.Num)
		if i >= 0 && i < len(obj.Items) {
			return obj.Items[i], nil
		}
		return UndefValue(), nil
	}
	keyID, err := vm.StringOf(idx)
	if err != nil {
		return UndefValue(), err
	}
	return vm.GetObj(v.Obj, vm.Text(keyID))
}

// IsIterable reports whether v can be iterated with for-of.
func (vm *VM) IsIterable(v Value) bool {
	if v.Kind == KindStr {
		return true
	}
	if v.Kind == KindObj && int(v.Obj) < len(vm.Heap) {
		k := vm.Heap[v.Obj].Kind
		return k == ObjArray || k == ObjIterator
	}
	return false
}

// GetIterator returns an iterator object over v's code points (for strings) or elements.
func (vm *VM) GetIterator(v Value) (Value, error) {
	// Build an iterator over string code points or array items.
	switch v.Kind {
	case KindStr:
		units := vm.Atoms.SRef(v.Str).UTF16()
		items := make([]Value, 0, len(units))
		for i := 0; i < len(units); i++ {
			if isHighSurrogate(units[i]) && i+1 < len(units) && isLowSurrogate(units[i+1]) {
				items = append(items, StrValue(vm.Atoms.AllocUnits(units[i:i+2])))
				i++
			} else {
				items = append(items, vm.CharStr(units[i]))
			}
		}
		id := vm.allocObj(&Object{Kind: ObjIterator, IterItems: items})
		return ObjValue(id), nil
	case KindObj:
		obj := vm.Heap[v.Obj]
		if obj.Kind == ObjArray {
			items := make([]Value, len(obj.Items))
			copy(items, obj.Items)
			id := vm.allocObj(&Object{Kind: ObjIterator, IterItems: items})
			return ObjValue(id), nil
		}
		if obj.Kind == ObjIterator {
			return v, nil
		}
	}
	return UndefValue(), vm.NotIterableError(v)
}

// ConvertsByCall reports whether converting v with hint requires invoking a user method.
func (vm *VM) ConvertsByCall(v Value, _ Hint) bool {
	return v.Kind == KindObj && int(v.Obj) < len(vm.Heap) && vm.Heap[v.Obj].ToPrim != nil
}

// EnterNative pushes a resumable native frame and runs it to completion when callbacks are Go functions.
func (vm *VM) EnterNative(op NativeOp, callee ObjectID, this Value, slots []Value) (Value, error) {
	// Push frame and drive ReplaceWith loop directly for synchronous Go callbacks.
	copied := make([]Value, len(slots))
	copy(copied, slots)
	fr := &NativeFrame{
		Op:     op,
		Callee: callee,
		This:   this,
		Slots:  copied,
	}
	vm.Frames = append(vm.Frames, fr)
	defer func() {
		vm.Frames = vm.Frames[:len(vm.Frames)-1]
	}()

	if op == NativeOpReplaceWith {
		return vm.runReplaceWith(fr)
	}
	return UndefValue(), nil
}

func (vm *VM) runReplaceWith(fr *NativeFrame) (Value, error) {
	input := FrameInput{Kind: InputStart}
	for {
		step, err := ReplaceWithStep(vm, fr, input)
		if err != nil {
			return UndefValue(), err
		}
		if step.Kind == StepDone {
			return step.Value, nil
		}
		if step.IsConvert {
			prim, convErr := vm.convertValue(step.ConvValue, step.ConvHint)
			if convErr != nil {
				input = FrameInput{Kind: InputThrew, Err: convErr}
				continue
			}
			input = FrameInput{Kind: InputReturned, Value: prim}
			continue
		}
		res, callErr := vm.invokeCallback(step.Callee, step.Args)
		if callErr != nil {
			input = FrameInput{Kind: InputThrew, Err: callErr}
			continue
		}
		input = FrameInput{Kind: InputReturned, Value: res}
	}
}

func (vm *VM) invokeCallback(callee Value, args []Value) (Value, error) {
	if callee.Kind != KindObj || int(callee.Obj) >= len(vm.Heap) {
		return UndefValue(), vm.TypeError("callback is not a function")
	}
	obj := vm.Heap[callee.Obj]
	if obj.Callback != nil {
		return obj.Callback(vm, args)
	}
	if obj.Fn != nil {
		return obj.Fn(vm, UndefValue(), args, callee.Obj)
	}
	return UndefValue(), vm.TypeError("callback is not a function")
}

// EnterForOf drives a ForOfHandler over source and returns the final result.
func (vm *VM) EnterForOf(handler ForOfHandler, callee ObjectID, this Value, source Value, extra []Value) (Value, error) {
	// Materialize iterator and feed each item to handler.
	iterVal, err := vm.GetIterator(source)
	if err != nil {
		return UndefValue(), err
	}
	slots := make([]Value, len(extra))
	copy(slots, extra)
	fr := &NativeFrame{
		Op:     NativeOpCallbacks,
		Sub:    SubSumPrecise,
		Callee: callee,
		This:   this,
		Slots:  slots,
	}
	iterObj := vm.Heap[iterVal.Obj]
	for iterObj.IterIndex < len(iterObj.IterItems) {
		item := iterObj.IterItems[iterObj.IterIndex]
		iterObj.IterIndex++
		flow, itemErr := handler.Item(vm, fr, item)
		if itemErr != nil {
			return UndefValue(), itemErr
		}
		if flow == FlowBreak {
			break
		}
	}
	return handler.Finish(vm, fr)
}

func (vm *VM) convertValue(v Value, hint Hint) (Value, error) {
	if v.Kind != KindObj || int(v.Obj) >= len(vm.Heap) {
		return v, nil
	}
	if vm.IsOpaqueOperand(v) {
		return v, nil
	}
	obj := vm.Heap[v.Obj]
	if obj.ToPrim != nil {
		return obj.ToPrim(vm, hint)
	}
	return v, nil
}

// Conversions coordinates ordered ToPrimitive conversions across receiver and arguments.
type Conversions struct {
	ran bool
}

// Convert converts each value in list using the corresponding hint (or the last hint if shorter).
func (c *Conversions) Convert(vm *VM, hints []Hint, list []Value) error {
	for i, v := range list {
		if v.Kind != KindObj {
			continue
		}
		hint := HintDefault
		if len(hints) > 0 {
			if i < len(hints) {
				hint = hints[i]
			} else {
				hint = hints[len(hints)-1]
			}
		}
		conv, err := vm.convertValue(v, hint)
		if err != nil {
			return err
		}
		list[i] = conv
		c.ran = true
	}
	return nil
}

// Converted converts a copy of src and returns the converted slice.
func (c *Conversions) Converted(vm *VM, hints []Hint, src []Value) ([]Value, error) {
	out := make([]Value, len(src))
	copy(out, src)
	if err := c.Convert(vm, hints, out); err != nil {
		return nil, err
	}
	return out, nil
}

// Handoff accounts for fuel when handing off to a callback frame.
func (c *Conversions) Handoff(vm *VM) {
	if c.ran {
		vm.FuelSteps++
	}
}

// Finish completes a conversion scope and returns the result unchanged.
func (c *Conversions) Finish(vm *VM, res Value, err error) (Value, error) {
	if c.ran {
		vm.FuelSteps++
	}
	return res, err
}

// WithPrimitives converts a list of values with hints and invokes body.
func WithPrimitives(vm *VM, hints []Hint, vals []Value, body func(*VM, []Value) (Value, error)) (Value, error) {
	// Convert all values once before invoking body, then finalize conversion fuel.
	var c Conversions
	converted, err := c.Converted(vm, hints, vals)
	if err != nil {
		return UndefValue(), err
	}
	res, err := body(vm, converted)
	return c.Finish(vm, res, err)
}

// Arg returns args[i] or undefined if i is out of bounds.
func Arg(args []Value, i int) Value {
	if i < 0 || i >= len(args) {
		return UndefValue()
	}
	return args[i]
}

// ToIndex converts an index argument relative to length, applying defaultIdx when undefined.
func ToIndex(vm *VM, v Value, length, defaultIdx int) (int, error) {
	// Clamp negative indices from the end and positive indices to length.
	if v.Kind == KindUndef {
		return defaultIdx, nil
	}
	n, err := vm.NumberOf(v)
	if err != nil {
		return 0, err
	}
	i := ToInteger(n)
	if i < 0 {
		i += float64(length)
		if i < 0 {
			return 0, nil
		}
	}
	if i > float64(length) {
		return length, nil
	}
	return int(i), nil
}

// AsRegExp returns the RegExp Object if v is a RegExp object, else nil.
func AsRegExp(vm *VM, v Value) *Object {
	if v.Kind != KindObj || int(v.Obj) >= len(vm.Heap) {
		return nil
	}
	obj := vm.Heap[v.Obj]
	if obj.Kind == ObjRegExp {
		return obj
	}
	return nil
}

// RegExpSplit splits subject s by regular expression re up to limit.
func RegExpSplit(vm *VM, s StrID, re *Object, limitVal Value) (Value, error) {
	// Resolve limit per ECMA-262 RegExp.prototype[@@split].
	limit := int(math.MaxUint32)
	if limitVal.Kind != KindUndef {
		n, err := vm.NumberOf(limitVal)
		if err != nil {
			return UndefValue(), err
		}
		limit = int(ToUint32(n))
	}
	if limit == 0 {
		return vm.NewArray(nil), nil
	}
	text := vm.Text(s)
	locs := re.RegExp.FindAllStringSubmatchIndex(text, -1)
	if len(locs) == 0 {
		return vm.NewArray([]Value{StrValue(s)}), nil
	}
	parts := make([]Value, 0, len(locs)+1)
	last := 0
	for _, loc := range locs {
		if len(parts) >= limit {
			break
		}
		parts = append(parts, vm.StringVal(text[last:loc[0]]))

		// Include capturing groups if present.
		for g := 2; g < len(loc) && len(parts) < limit; g += 2 {
			if loc[g] < 0 {
				parts = append(parts, UndefValue())
			} else {
				parts = append(parts, vm.StringVal(text[loc[g]:loc[g+1]]))
			}
		}
		last = loc[1]
	}
	if len(parts) < limit {
		parts = append(parts, vm.StringVal(text[last:]))
	}
	return vm.NewArray(parts), nil
}

// RegExpMatch executes String.prototype.match against a RegExp or string pattern.
func RegExpMatch(vm *VM, s StrID, pat Value) (Value, error) {
	// Convert non-RegExp pattern to a RegExp.
	reObj, err := toRegExpObj(vm, pat, "")
	if err != nil {
		return UndefValue(), err
	}
	text := vm.Text(s)
	if strings.Contains(reObj.RegExpFlag, "g") {
		matches := reObj.RegExp.FindAllString(text, -1)
		if len(matches) == 0 {
			return NullValue(), nil
		}
		items := make([]Value, len(matches))
		for i, m := range matches {
			items[i] = vm.StringVal(m)
		}
		return vm.NewArray(items), nil
	}
	loc := reObj.RegExp.FindStringSubmatchIndex(text)
	if loc == nil {
		return NullValue(), nil
	}
	return buildMatchArray(vm, text, loc), nil
}

// RegExpMatchAll executes String.prototype.matchAll and returns an iterator of match arrays.
func RegExpMatchAll(vm *VM, s StrID, pat Value) (Value, error) {
	// Require the global flag when a RegExp is passed directly.
	reObj := AsRegExp(vm, pat)
	if reObj != nil {
		if !strings.Contains(reObj.RegExpFlag, "g") {
			return UndefValue(), vm.TypeError("String.prototype.matchAll called with a non-global RegExp argument")
		}
	} else {
		var err error
		reObj, err = toRegExpObj(vm, pat, "g")
		if err != nil {
			return UndefValue(), err
		}
	}
	text := vm.Text(s)
	locs := reObj.RegExp.FindAllStringSubmatchIndex(text, -1)
	items := make([]Value, len(locs))
	for i, loc := range locs {
		items[i] = buildMatchArray(vm, text, loc)
	}
	id := vm.allocObj(&Object{Kind: ObjIterator, IterItems: items})
	return ObjValue(id), nil
}

// RegExpSearch executes String.prototype.search and returns the UTF-16 offset or -1.
func RegExpSearch(vm *VM, s StrID, pat Value) (Value, error) {
	// Compile pattern and convert the byte offset of the first match to UTF-16 code units.
	reObj, err := toRegExpObj(vm, pat, "")
	if err != nil {
		return UndefValue(), err
	}
	text := vm.Text(s)
	loc := reObj.RegExp.FindStringIndex(text)
	if loc == nil {
		return NumValue(-1), nil
	}
	offset := len(UnitsOf(text[:loc[0]]))
	return NumValue(float64(offset)), nil
}

// RegExpReplace executes String.prototype.replace / replaceAll with a RegExp pattern.
func RegExpReplace(vm *VM, c *Conversions, s StrID, reObj *Object, rep Value, all bool) (Value, error) {
	// replaceAll requires a global RegExp.
	if all && !strings.Contains(reObj.RegExpFlag, "g") {
		return UndefValue(), vm.TypeError("String.prototype.replaceAll called with a non-global RegExp argument")
	}
	global := all || strings.Contains(reObj.RegExpFlag, "g")
	text := vm.Text(s)
	var locs [][]int
	if global {
		locs = reObj.RegExp.FindAllStringSubmatchIndex(text, -1)
	} else if loc := reObj.RegExp.FindStringSubmatchIndex(text); loc != nil {
		locs = [][]int{loc}
	}
	callable := vm.SupportedCallback(rep)
	if callable {
		c.Handoff(vm)
	}
	if len(locs) == 0 {
		if callable {
			vm.BytecodeBuiltins++
		}
		return StrValue(s), nil
	}
	if callable {
		gaps := make([]Value, 0, len(locs))
		calls := make([][]Value, 0, len(locs))
		last := 0
		for _, loc := range locs {
			gaps = append(gaps, vm.StringVal(text[last:loc[0]]))
			callArgs := make([]Value, 0, len(loc)/2+2)
			callArgs = append(callArgs, vm.StringVal(text[loc[0]:loc[1]]))
			for g := 2; g < len(loc); g += 2 {
				if loc[g] < 0 {
					callArgs = append(callArgs, UndefValue())
				} else {
					callArgs = append(callArgs, vm.StringVal(text[loc[g]:loc[g+1]]))
				}
			}
			offset := float64(len(UnitsOf(text[:loc[0]])))
			callArgs = append(callArgs, NumValue(offset), StrValue(s))
			calls = append(calls, callArgs)
			last = loc[1]
		}
		tail := vm.StringVal(text[last:])
		return EnterReplaceWith(vm, rep, gaps, calls, tail, true)
	}
	repID, err := vm.StringOf(rep)
	if err != nil {
		return UndefValue(), err
	}
	tmpl := vm.Text(repID)
	var out strings.Builder
	out.Grow(len(text))
	last := 0
	for _, loc := range locs {
		out.WriteString(text[last:loc[0]])
		out.WriteString(expandReplacement(tmpl, text[loc[0]:loc[1]], loc[0], text))
		last = loc[1]
	}
	out.WriteString(text[last:])
	return vm.StringVal(out.String()), nil
}

func toRegExpObj(vm *VM, pat Value, defaultFlags string) (*Object, error) {
	if re := AsRegExp(vm, pat); re != nil {
		return re, nil
	}
	patStr := ""
	if pat.Kind != KindUndef {
		id, err := vm.StringOf(pat)
		if err != nil {
			return nil, err
		}
		patStr = vm.Text(id)
	}
	reVal, err := vm.NewRegExp(patStr, defaultFlags)
	if err != nil {
		return nil, err
	}
	return vm.Heap[reVal.Obj], nil
}

func buildMatchArray(vm *VM, text string, loc []int) Value {
	items := make([]Value, 0, len(loc)/2)
	for g := 0; g < len(loc); g += 2 {
		if loc[g] < 0 {
			items = append(items, UndefValue())
		} else {
			items = append(items, vm.StringVal(text[loc[g]:loc[g+1]]))
		}
	}
	arr := vm.NewArray(items)
	vm.Heap[arr.Obj].Props["index"] = NumValue(float64(len(UnitsOf(text[:loc[0]]))))
	vm.Heap[arr.Obj].Props["input"] = vm.StringVal(text)
	return arr
}
