package core

import (
	"math"
	"strconv"
)

// maxArgumentsPrealloc caps the snapshot capacity reserved up front by argumentsValues.
const maxArgumentsPrealloc = 1 << 16

// maxIntAsFloat is the smallest float64 at or above which conversion to int would overflow.
const maxIntAsFloat = float64(math.MaxInt)

// MethodSpec describes a native method for bulk installation via VM.Methods.
type MethodSpec struct {
	// Name is the method's property name.
	Name string
	// Length is the method's declared parameter count.
	Length uint8
	// Fn is the native function that implements the method.
	Fn NativeFunc
}

// Arg returns args[index] when in bounds, or undefined otherwise.
func Arg(args []Value, index int) Value {
	if index >= 0 && index < len(args) {
		return args[index]
	}
	return UndefValue()
}

// BudgetPoint checks execution time and heap limits every mask+1 iterations
// inside long-running native loops.
func BudgetPoint(vm *VM, iter, mask int) error {
	if (iter & mask) != mask {
		return nil
	}
	return budgetPointSlow(vm)
}

func budgetPointSlow(vm *VM) error {
	// Check wall-clock / slice limit first.
	if err := vm.CheckTime(); err != nil {
		return err
	}
	// Check heap metering when active and not replaying.
	if vm.HeapMeter != nil && vm.ReplayMeter == nil {
		vm.HeapPoint(0)
		if vm.Fatal != nil {
			return &ThrownError{Value: UndefValue()}
		}
	}
	return nil
}

// NativeFn allocates a native function object with default fast-math mode.
func (vm *VM) NativeFn(name string, length uint8, fn NativeFunc, data Value) Value {
	return vm.NativeFnFast(name, length, fn, data, FastMathNone)
}

// NativeFnFast allocates a native function object with an explicit fast-math tag.
func (vm *VM) NativeFnFast(name string, length uint8, fn NativeFunc, data Value, fast FastMath) Value {
	// Allocate the native callable inheriting from Function.prototype.
	nameAtom := vm.Atoms.InternStatic(name)
	proto := vm.Realm.FunctionProto
	obj := NewObj(&proto, ObjNative)
	obj.Native = &NativeInfo{
		Fn:     fn,
		Data:   data,
		Name:   nameAtom,
		Length: length,
		Ctor:   false,
		Fast:   fast,
	}
	return ObjValue(vm.Alloc(obj))
}

// FastMethod creates a fast-path native function and defines it as a hidden property on target.
func (vm *VM) FastMethod(target ID, name string, length uint8, fn NativeFunc, fast FastMath) Value {
	// Create the method and attach it as non-enumerable on target.
	v := vm.NativeFnFast(name, length, fn, UndefValue(), fast)
	key := vm.Atoms.Intern(name)
	vm.DefineHidden(target, key, v)
	return v
}

// Method creates a native function and defines it as a hidden property on target.
func (vm *VM) Method(target ID, name string, length uint8, fn NativeFunc) Value {
	// Create the method and attach it as non-enumerable on target.
	v := vm.NativeFn(name, length, fn, UndefValue())
	key := vm.Atoms.Intern(name)
	vm.DefineHidden(target, key, v)
	return v
}

// Methods installs a list of native methods on target.
func (vm *VM) Methods(target ID, list []MethodSpec) {
	for _, spec := range list {
		vm.Method(target, spec.Name, spec.Length, spec.Fn)
	}
}

// Constant defines a read-only, non-enumerable, non-configurable property on target.
func (vm *VM) Constant(target ID, name string, v Value) {
	key := vm.Atoms.InternStatic(name)
	vm.Heap.MarkContained(v)
	vm.Heap.Get(target).Props.Insert(key, v, FixedFlags)
}

// Ctor creates a constructor function bound to proto and registers it as a global.
func (vm *VM) Ctor(name string, length uint8, fn NativeFunc, proto ID, data Value) ID {
	// Allocate the constructor object inheriting from Function.prototype.
	nameAtom := vm.Atoms.InternStatic(name)
	fp := vm.Realm.FunctionProto
	obj := NewObj(&fp, ObjNative)
	obj.Native = &NativeInfo{
		Fn:     fn,
		Data:   data,
		Name:   nameAtom,
		Length: length,
		Ctor:   true,
		Fast:   FastMathNone,
	}
	c := vm.Alloc(obj)

	// Link constructor.prototype and proto.constructor, then publish the global.
	vm.Heap.Get(c).Props.Insert(vm.Names.Prototype, ObjValue(proto), FixedFlags)
	vm.DefineHidden(proto, vm.Names.Constructor, ObjValue(c))
	vm.Global(name, ObjValue(c))
	return c
}

// Global binds name to v in the VM's global environment map.
func (vm *VM) Global(name string, v Value) {
	a := vm.Atoms.InternStatic(name)
	vm.GlobalMap[a] = v
}

// Plain allocates an ordinary object with the given prototype.
func (vm *VM) Plain(proto ID) ID {
	p := proto
	return vm.Alloc(NewObj(&p, ObjOrdinary))
}

// NativeData returns the callee-associated data value for a native function object,
// or undefined if callee is not a native function.
func (vm *VM) NativeData(callee ID) Value {
	obj := vm.Heap.Get(callee)
	if obj.Kind == ObjNative && obj.Native != nil {
		return obj.Native.Data
	}
	return UndefValue()
}

// IterResult constructs a standard iterator result object { value, done }.
func (vm *VM) IterResult(value Value, done bool) Value {
	// Allocate a plain object and populate value and done in canonical order.
	id := vm.NewObject()
	vm.Heap.MarkContained(value)
	props := &vm.Heap.Get(id).Props
	props.PushNew(vm.Names.Value, value, DefaultFlags)
	props.PushNew(vm.Names.Done, BoolValue(done), DefaultFlags)
	return ObjValue(id)
}

// Setup initializes core prototypes, built-in modules, and global constants on an empty heap.
func (vm *VM) Setup() {
	// Skip setup when the VM was already initialized from an Image.
	if vm.Heap.Len() != 0 {
		return
	}

	// Create Object.prototype, the root of the prototype chain.
	objectProto := vm.Alloc(NewObj(nil, ObjOrdinary))
	vm.Realm.ObjectProto = objectProto

	// Create Function.prototype as a native function that returns undefined.
	emptyName := vm.Atoms.InternStatic("")
	fpObj := NewObj(&objectProto, ObjNative)
	fpObj.Native = &NativeInfo{
		Fn:     functionProtoCall,
		Data:   UndefValue(),
		Name:   emptyName,
		Length: 0,
		Ctor:   false,
		Fast:   FastMathNone,
	}
	functionProto := vm.Alloc(fpObj)
	vm.Realm.FunctionProto = functionProto

	// Create Array.prototype as an empty array.
	arrayProtoObj := NewObj(&objectProto, ObjArray)
	vm.Realm.ArrayProto = vm.Alloc(arrayProtoObj)

	// Allocate the primitive wrapper prototypes and Error.prototype.
	vm.Realm.StringProto = vm.Plain(objectProto)
	vm.Realm.NumberProto = vm.Plain(objectProto)
	vm.Realm.BooleanProto = vm.Plain(objectProto)
	vm.Realm.SymbolProto = vm.Plain(objectProto)
	vm.Realm.ErrorProto = vm.Plain(objectProto)

	// Derive the TypeError, RangeError, SyntaxError, ReferenceError and
	// AggregateError prototypes from Error.prototype.
	ep := vm.Realm.ErrorProto
	vm.Realm.TypeErrorProto = vm.Plain(ep)
	vm.Realm.RangeErrorProto = vm.Plain(ep)
	vm.Realm.SyntaxErrorProto = vm.Plain(ep)
	vm.Realm.ReferenceErrorProto = vm.Plain(ep)
	vm.Realm.AggregateErrorProto = vm.Plain(ep)

	// Allocate the Promise, Map, Set and Iterator prototypes.
	vm.Realm.PromiseProto = vm.Plain(objectProto)
	vm.Realm.MapProto = vm.Plain(objectProto)
	vm.Realm.SetProto = vm.Plain(objectProto)
	vm.Realm.IterProto = vm.Plain(objectProto)

	// Wire GeneratorPrototype and GeneratorFunction.prototype with read-only constructor.
	ip := vm.Realm.IterProto
	vm.Realm.GeneratorProto = vm.Plain(ip)
	gfp := vm.Plain(functionProto)
	vm.Realm.GeneratorFunctionProto = gfp
	vm.Heap.Get(vm.Realm.GeneratorProto).Props.PushNew(vm.Names.Constructor, ObjValue(gfp), FixedFlags)

	// Create the shared argumentsValues iterator helper.
	valuesFn := vm.NativeFn("argumentsValues", 0, argumentsValues, UndefValue())
	if id, ok := valuesFn.AsObj(); ok {
		vm.Realm.ArgumentsValues = id
	}

	// Run the core module setup hooks and the async iteration setup.
	vm.Hooks.ObjectSetup(vm)
	vm.Hooks.ArraySetup(vm)
	vm.Hooks.StringSetup(vm)
	vm.Hooks.CollectionsSetup(vm)
	vm.Hooks.IteratorSetup(vm)
	vm.Hooks.IteratorSetupHelpers(vm)
	vm.SetupAsyncIteration()

	// Install the NaN, Infinity and undefined globals.
	vm.Global("NaN", NumValue(math.NaN()))
	vm.Global("Infinity", NumValue(math.Inf(1)))
	vm.Global("undefined", UndefValue())
}

func functionProtoCall(_ *VM, _ Value, _ []Value, _ ID) (Value, error) {
	return UndefValue(), nil
}

// ThisObj extracts the receiver's object ID or returns a TypeError naming what.
func ThisObj(vm *VM, this Value, what string) (ID, error) {
	if this.Kind == KindObj {
		return this.ObjID, nil
	}
	return 0, &ThrownError{Value: vm.TypeError(what + " called on a non-object")}
}

// ConvertCatching pushes a throw-catching handler for fr and invokes fr.Convert.
func ConvertCatching(vm *VM, fr Frame, v Value, hint Hint) (Step, error) {
	sp := uint32(len(vm.Stack) - fr.Base())
	vm.Handlers = append(vm.Handlers, Handler{PC: ThrewPC, SP: sp})
	return fr.Convert(vm, v, hint)
}

// ToIndex converts v to a clamped sequence index in [0, length], defaulting to defaultIdx when undefined.
func ToIndex(vm *VM, v Value, length, defaultIdx int) (int, error) {
	// Undefined selects the caller-supplied default index.
	if v.Kind == KindUndef {
		return defaultIdx, nil
	}

	// Convert to integer and clamp negative offsets from length and positive offsets to length.
	num, err := vm.NumberOf(v)
	if err != nil {
		return 0, err
	}
	n := ToInteger(num)
	if n < 0 {
		return int(math.Max(float64(length)+n, 0)), nil
	}
	return int(math.Min(n, float64(length))), nil
}

// clampLengthToInt converts an integral length to int, mapping negative values
// to 0 and saturating +Infinity or out-of-range values at math.MaxInt instead of
// relying on undefined float-to-int overflow.
func clampLengthToInt(length float64) int {
	switch {
	case math.IsNaN(length) || length <= 0:
		return 0
	case length >= maxIntAsFloat:
		return math.MaxInt
	default:
		return int(length)
	}
}

// argumentsValues implements an arguments object's [Symbol.iterator] by snapshotting
// indexed properties up to its length.
func argumentsValues(vm *VM, this Value, _ []Value, _ ID) (Value, error) {
	// Require an object receiver.
	if this.Kind != KindObj {
		return UndefValue(), &ThrownError{Value: vm.TypeError("argumentsValues called on a non-object.")}
	}
	id := this.ObjID

	// Read and normalize the length property.
	lenVal, err := vm.GetCalling(id, vm.Names.Length)
	if err != nil {
		return UndefValue(), err
	}
	lenNum, err := vm.NumberOf(lenVal)
	if err != nil {
		return UndefValue(), err
	}
	n := clampLengthToInt(ToInteger(lenNum))

	// Snapshot indexed elements into a ListIter object.
	capHint := n
	if capHint > maxArgumentsPrealloc {
		capHint = maxArgumentsPrealloc
	}
	items := make([]Value, 0, capHint)
	for i := 0; i < n; i++ {
		k := vm.Atoms.Intern(strconv.Itoa(i))
		elem, err := vm.GetCalling(id, k)
		if err != nil {
			return UndefValue(), err
		}
		items = append(items, elem)
	}

	// Wrap the snapshotted items in a ListIter inheriting from Iterator.prototype.
	proto := vm.Realm.IterProto
	iterObj := NewObj(&proto, ObjListIter)
	iterObj.ListItems = items
	iterObj.IterPos = 0
	return ObjValue(vm.Alloc(iterObj)), nil
}
