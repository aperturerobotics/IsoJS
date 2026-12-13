package builtins

import (
	"fmt"
	"math"
	"regexp"
	"strings"
)

// VM is the execution environment for String, Number, and Math builtins.
type VM struct {
	// Atoms holds the interned and allocated strings.
	Atoms *StringTable
	// Heap holds the objects, and slot 0 is a sentinel.
	Heap []*Object
	// Globals holds the global variables.
	Globals map[string]Value
	// Realm holds the ids of the built-in prototypes and objects.
	Realm Realm
	// RNG is the state of the random number generator.
	RNG uint64
	// Host holds the host-provided capabilities.
	Host HostHooks
	// Locale is the locale provider, or nil when there is none.
	Locale LocaleProvider
	// MaxStringLen is the upper bound on string length in UTF-16 code units.
	MaxStringLen int
	// MaxArrayLen is the upper bound on array length.
	MaxArrayLen int
	// Stack is the value stack.
	Stack []Value
	// Frames holds the active resumable native frames, innermost last.
	Frames []*NativeFrame
	// FuelNativeCalls counts the native calls the built-ins made, for fuel
	// accounting.
	FuelNativeCalls int
	// FuelSteps counts the steps the built-ins ran, for fuel accounting.
	FuelSteps int
	// FuelMethodCalls counts the method calls the built-ins made, for fuel
	// accounting.
	FuelMethodCalls int
	// BytecodeBuiltins counts the built-in calls that stood in for bytecode.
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

	// Run the replace operation to completion, and treat any other operation as a
	// no-op.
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
	// Reject a callee that is not a heap object, then call the Go callback if the
	// object has one, else its native function.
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
	// Return values that are not heap objects, or are opaque operands, unchanged,
	// then apply the object's own conversion.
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
