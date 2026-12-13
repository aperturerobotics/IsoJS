package strbuiltin

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

// VM is the execution environment: heap, globals, intrinsics, and host hooks.
type VM struct {
	// Heap holds the objects of the heap by id; slot 0 is reserved.
	Heap []*Object
	// Globals maps the names of the global bindings to their values.
	Globals map[string]Value
	// Realm holds the intrinsic prototypes.
	Realm Realm

	// Locale performs locale-sensitive comparison and formatting when set; without
	// it comparison orders by NFC code units and numbers format as ToString.
	Locale LocaleProvider
	// Random supplies Math.random values when set; otherwise a xorshift generator
	// seeded by RNG is used.
	Random RandomSource
	// RNG is the state of the fallback Math.random generator; it must be non-zero.
	RNG uint64

	// MaxStringLength bounds the strings built-ins produce.
	MaxStringLength int
	// MaxArrayLength bounds the arrays built-ins produce or read.
	MaxArrayLength int
}

// NewVM creates a VM with its intrinsic prototypes but no globals; call Setup to install String, Number, and Math.
func NewVM() *VM {
	// Create the VM with an empty heap whose slot 0 is reserved, and with the
	// default limits and random seed.
	vm := &VM{
		Heap:            []*Object{nil}, // ObjID 0 is reserved
		Globals:         make(map[string]Value),
		RNG:             defaultRNGSeed,
		MaxStringLength: DefaultMaxStringLength,
		MaxArrayLength:  DefaultMaxArrayLength,
	}

	// Create the core prototypes, with Object.prototype first so the others
	// inherit from it.
	r := &vm.Realm
	r.ObjectProto = vm.Alloc(&Object{Kind: ObjOrdinary})
	r.FunctionProto = vm.NewObjectWithProto(r.ObjectProto)
	r.ArrayProto = vm.NewObjectWithProto(r.ObjectProto)
	r.StringProto = vm.NewObjectWithProto(r.ObjectProto)
	r.NumberProto = vm.NewObjectWithProto(r.ObjectProto)
	r.RegExpProto = vm.NewObjectWithProto(r.ObjectProto)
	r.PromiseProto = vm.NewObjectWithProto(r.ObjectProto)

	// Create the iterator prototype and the prototypes of array and string
	// iterators, which inherit from it.
	r.IteratorProto = vm.NewObjectWithProto(r.ObjectProto)
	r.ArrayIteratorProto = vm.NewObjectWithProto(r.IteratorProto)
	r.StringIteratorProto = vm.NewObjectWithProto(r.IteratorProto)

	// Install the intrinsic methods and return the VM.
	vm.installIntrinsics()
	return vm
}

// installIntrinsics defines the few Object, Function, Array, and iterator
// methods that conversions and iteration rely on.
func (vm *VM) installIntrinsics() {
	// Define the toString and valueOf methods that conversions rely on.
	r := vm.Realm
	vm.Method(r.ObjectProto, "toString", 0, objectToString)
	vm.Method(r.ObjectProto, "valueOf", 0, func(_ *VM, this Value, _ []Value, _ ObjID) (Value, error) {
		return this, nil
	})
	vm.Method(r.FunctionProto, "toString", 0, func(vm *VM, this Value, _ []Value, _ ObjID) (Value, error) {
		return StringValue(vm.builtinString(this)), nil
	})
	vm.Method(r.ArrayProto, "toString", 0, func(vm *VM, this Value, _ []Value, _ ObjID) (Value, error) {
		return vm.arrayJoin(this)
	})
	vm.Method(r.RegExpProto, "toString", 0, func(vm *VM, this Value, _ []Value, _ ObjID) (Value, error) {
		return StringValue(vm.builtinString(this)), nil
	})

	// Make iterators iterable, give arrays a values method, and define the next
	// methods of array and string iterators.
	self := vm.NewFunction("[Symbol.iterator]", 0, func(_ *VM, this Value, _ []Value, _ ObjID) (Value, error) {
		return this, nil
	})
	vm.DefineHidden(r.IteratorProto, SymKey(SymbolIterator), self)
	vm.DefineHidden(r.ArrayProto, SymKey(SymbolIterator), vm.NewFunction("values", 0, arrayValues))
	vm.Method(r.ArrayIteratorProto, "next", 0, arrayIteratorNext)
	vm.Method(r.StringIteratorProto, "next", 0, stringIteratorNext)
}

// Alloc adds o to the heap and returns its id.
func (vm *VM) Alloc(o *Object) ObjID {
	vm.Heap = append(vm.Heap, o)
	return ObjID(len(vm.Heap) - 1)
}

// Object returns the object id refers to, or nil.
func (vm *VM) Object(id ObjID) *Object {
	if id == 0 || int(id) >= len(vm.Heap) {
		return nil
	}
	return vm.Heap[id]
}

// objectOf returns the object v refers to, or nil when v is not an object.
func (vm *VM) objectOf(v Value) *Object {
	if v.Kind != KindObj {
		return nil
	}
	return vm.Object(v.Obj)
}

// NewObjectWithProto allocates an ordinary object with the given prototype.
func (vm *VM) NewObjectWithProto(proto ObjID) ObjID {
	return vm.Alloc(&Object{Kind: ObjOrdinary, Proto: proto})
}

// NewObject allocates an ordinary object inheriting from Object.prototype.
func (vm *VM) NewObject() ObjID { return vm.NewObjectWithProto(vm.Realm.ObjectProto) }

// NewArray allocates an array holding items.
func (vm *VM) NewArray(items []Value) Value {
	if items == nil {
		items = []Value{}
	}
	return ObjectValue(vm.Alloc(&Object{Kind: ObjArray, Proto: vm.Realm.ArrayProto, Items: items}))
}

// NewPromise allocates a promise object, an opaque operand built-ins refuse as data.
func (vm *VM) NewPromise() Value {
	return ObjectValue(vm.Alloc(&Object{Kind: ObjPromise, Proto: vm.Realm.PromiseProto}))
}

// NewNamespace allocates a module namespace object, an opaque operand built-ins refuse as data.
func (vm *VM) NewNamespace() Value {
	return ObjectValue(vm.Alloc(&Object{Kind: ObjNamespace}))
}

// NewDate allocates a Date object holding the time value t.
func (vm *VM) NewDate(t float64) Value {
	return ObjectValue(vm.Alloc(&Object{Kind: ObjDate, Proto: vm.Realm.ObjectProto, Time: t}))
}

// NewFunction allocates a native function object with name and length properties.
func (vm *VM) NewFunction(name string, length int, fn NativeFunc) Value {
	return vm.newFunction(name, length, fn, FastNone)
}

func (vm *VM) newFunction(name string, length int, fn NativeFunc, fast FastMath) Value {
	// Allocate the function object, then define its length and name properties.
	id := vm.Alloc(&Object{
		Kind:   ObjFunction,
		Proto:  vm.Realm.FunctionProto,
		Fn:     fn,
		Name:   name,
		Length: length,
		Fast:   fast,
	})
	o := vm.Heap[id]
	o.setProp(Property{Key: Key("length"), Value: NumberValue(float64(length)), Configurable: true})
	o.setProp(Property{Key: Key("name"), Value: StringValue(name), Configurable: true})
	return ObjectValue(id)
}

// Define sets an own writable, enumerable, configurable data property.
func (vm *VM) Define(target ObjID, key PropKey, v Value) {
	if o := vm.Object(target); o != nil {
		o.setProp(Property{Key: key, Value: v, Writable: true, Enumerable: true, Configurable: true})
	}
}

// DefineHidden sets an own writable, non-enumerable, configurable data property, as built-in methods are.
func (vm *VM) DefineHidden(target ObjID, key PropKey, v Value) {
	if o := vm.Object(target); o != nil {
		o.setProp(Property{Key: key, Value: v, Writable: true, Configurable: true})
	}
}

// DefineGetter sets an own non-enumerable, configurable accessor property whose getter is the function getter.
func (vm *VM) DefineGetter(target ObjID, key PropKey, getter Value) {
	if o := vm.Object(target); o != nil {
		o.setProp(Property{Key: key, Getter: getter, Configurable: true})
	}
}

// Constant sets an own non-writable, non-enumerable, non-configurable data property.
func (vm *VM) Constant(target ObjID, name string, v Value) {
	if o := vm.Object(target); o != nil {
		o.setProp(Property{Key: Key(name), Value: v})
	}
}

// Method installs a native method on target.
func (vm *VM) Method(target ObjID, name string, length int, fn NativeFunc) Value {
	return vm.FastMethod(target, name, length, fn, FastNone)
}

// FastMethod installs a native method on target carrying an inline fast-path tag.
func (vm *VM) FastMethod(target ObjID, name string, length int, fn NativeFunc, fast FastMath) Value {
	f := vm.newFunction(name, length, fn, fast)
	vm.DefineHidden(target, Key(name), f)
	return f
}

// Methods installs a table of native methods on target.
func (vm *VM) Methods(target ObjID, specs []MethodSpec) {
	for _, m := range specs {
		vm.Method(target, m.Name, m.Length, m.Fn)
	}
}

// Ctor creates a constructor function linked with proto and binds it as a global.
func (vm *VM) Ctor(name string, length int, fn NativeFunc, proto ObjID) ObjID {
	// Create the function, link its prototype property to proto and the
	// constructor property of proto back to it, and bind it as a global.
	ctor := vm.NewFunction(name, length, fn)
	if o := vm.Object(ctor.Obj); o != nil {
		o.setProp(Property{Key: Key("prototype"), Value: ObjectValue(proto)})
	}
	vm.DefineHidden(proto, Key("constructor"), ctor)
	vm.Global(name, ctor)
	return ctor.Obj
}

// Global binds a global name.
func (vm *VM) Global(name string, v Value) { vm.Globals[name] = v }

// GetGlobal returns a global binding, or undefined.
func (vm *VM) GetGlobal(name string) Value {
	if v, ok := vm.Globals[name]; ok {
		return v
	}
	return Undefined()
}

// lookup finds key on id or its prototype chain.
func (vm *VM) lookup(id ObjID, key PropKey) (*Property, bool) {
	for cur := id; cur != 0; {
		o := vm.Object(cur)
		if o == nil {
			break
		}
		if p, ok := o.Prop(key); ok {
			return p, true
		}
		cur = o.Proto
	}
	return nil, false
}

// Get reads key from v, invoking accessors and consulting the prototype of primitives.
func (vm *VM) Get(v Value, key PropKey) (Value, error) {
	// Find the object that holds the property: the object itself, with array
	// length and elements answered directly, or the prototype of a string or
	// number, with string length and indexes answered directly; then read it,
	// calling a getter.
	var holder ObjID
	switch v.Kind {
	case KindObj:
		o := vm.Object(v.Obj)
		if o == nil {
			return Undefined(), nil
		}
		if o.Kind == ObjArray {
			if key.Sym == nil && key.Name == "length" {
				return NumberValue(float64(len(o.Items))), nil
			}
			if i, ok := arrayIndex(key); ok && i < len(o.Items) {
				return o.Items[i], nil
			}
		}
		holder = v.Obj
	case KindStr:
		if key.Sym == nil && key.Name == "length" {
			return NumberValue(float64(len16(v.Str))), nil
		}
		if i, ok := arrayIndex(key); ok {
			if u, ok := codeUnitAt(v.Str, i); ok {
				return StringValue(unitString(u)), nil
			}
		}
		holder = vm.Realm.StringProto
	case KindNum:
		holder = vm.Realm.NumberProto
	case KindUndef, KindUninit, KindNull:
		return Undefined(), vm.TypeError(fmt.Sprintf("Cannot read properties of %s", describeNullish(v)))
	default:
		return Undefined(), nil
	}
	p, ok := vm.lookup(holder, key)
	if !ok {
		return Undefined(), nil
	}
	if p.Getter.Kind == KindObj {
		return vm.Call(p.Getter, v)
	}
	return p.Value, nil
}

// GetIndex reads the element i of v.
func (vm *VM) GetIndex(v Value, i int) (Value, error) {
	return vm.Get(v, Key(itoa(i)))
}

// IsCallable reports whether v is a function.
func (vm *VM) IsCallable(v Value) bool {
	o := vm.objectOf(v)
	return o != nil && o.Kind == ObjFunction && o.Fn != nil
}

// SupportedCallback reports whether callback sites admit f: any function not marked NotCallback.
func (vm *VM) SupportedCallback(f Value) bool {
	o := vm.objectOf(f)
	return o != nil && o.Kind == ObjFunction && o.Fn != nil && !o.NotCallback
}

// Call invokes fn with this and args.
func (vm *VM) Call(fn Value, this Value, args ...Value) (Value, error) {
	if !vm.IsCallable(fn) {
		return Undefined(), vm.TypeError("Value is not callable.")
	}
	return vm.Heap[fn.Obj].Fn(vm, this, args, fn.Obj)
}

// Construct invokes fn as a constructor with new.
func (vm *VM) Construct(fn Value, args ...Value) (Value, error) {
	return vm.Call(fn, Uninit(), args...)
}

// CallMethod looks up name on target and calls it with target as this.
func (vm *VM) CallMethod(target Value, name string, args ...Value) (Value, error) {
	fn, err := vm.Get(target, Key(name))
	if err != nil {
		return Undefined(), err
	}
	if !vm.IsCallable(fn) {
		return Undefined(), vm.TypeError(fmt.Sprintf("%s is not a function", name))
	}
	return vm.Call(fn, target, args...)
}

// TypeError returns a TypeError.
func (vm *VM) TypeError(msg string) error { return &JSError{Name: TypeErrorName, Message: msg} }

// RangeError returns a RangeError.
func (vm *VM) RangeError(msg string) error { return &JSError{Name: RangeErrorName, Message: msg} }

// SyntaxError returns a SyntaxError.
func (vm *VM) SyntaxError(msg string) error { return &JSError{Name: SyntaxErrorName, Message: msg} }

// Error returns a plain Error.
func (vm *VM) Error(msg string) error { return &JSError{Name: ErrorName, Message: msg} }

// InvalidData returns the error for a value that is not data, such as an un-awaited promise.
func (vm *VM) InvalidData(msg string) error {
	return &JSError{Name: InvalidDataValueName, Message: msg}
}

// UnsupportedCallable returns the TypeError for a callable a callback site refuses.
func (vm *VM) UnsupportedCallable(name, role, example string) error {
	return vm.TypeError(fmt.Sprintf(
		"%s cannot use this callable as a %s; wrap it in an arrow function, e.g. %s.",
		name, role, example,
	))
}

// TypeOf returns the typeof string of v.
func (vm *VM) TypeOf(v Value) string {
	switch v.Kind {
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
	case KindSym:
		return "symbol"
	case KindObj:
		if vm.IsCallable(v) {
			return "function"
		}
		return "object"
	default:
		return "undefined"
	}
}

// IsOpaqueOperand reports whether v is a promise or a namespace, which conversions keep and data sites refuse.
func (vm *VM) IsOpaqueOperand(v Value) bool {
	o := vm.objectOf(v)
	return o != nil && (o.Kind == ObjPromise || o.Kind == ObjNamespace)
}

func (vm *VM) isNamespace(id ObjID) bool {
	o := vm.Object(id)
	return o != nil && o.Kind == ObjNamespace
}

// ToPrimitive converts an object to a primitive, consulting Symbol.toPrimitive, then valueOf and toString in the
// order the hint prefers. Primitives and opaque operands are returned unchanged.
func (vm *VM) ToPrimitive(v Value, hint Hint) (Value, error) {
	// Return primitives and opaque operands unchanged; call Symbol.toPrimitive
	// when present; otherwise try valueOf and toString in the order the hint
	// prefers and take the first primitive result.
	if v.Kind != KindObj || vm.IsOpaqueOperand(v) {
		return v, nil
	}
	exotic, err := vm.Get(v, SymKey(SymbolToPrimitive))
	if err != nil {
		return Undefined(), err
	}
	if !exotic.IsNullish() {
		if !vm.IsCallable(exotic) {
			return Undefined(), vm.TypeError("Symbol.toPrimitive is not a function")
		}
		r, err := vm.Call(exotic, v, StringValue(hint.String()))
		if err != nil {
			return Undefined(), err
		}
		if r.Kind == KindObj {
			return Undefined(), vm.TypeError("Cannot convert object to primitive value")
		}
		return r, nil
	}
	order := [2]string{"valueOf", "toString"}
	if hint == HintString {
		order = [2]string{"toString", "valueOf"}
	}
	for _, name := range order {
		fn, err := vm.Get(v, Key(name))
		if err != nil {
			return Undefined(), err
		}
		if !vm.IsCallable(fn) {
			continue
		}
		r, err := vm.Call(fn, v)
		if err != nil {
			return Undefined(), err
		}
		if r.Kind != KindObj {
			return r, nil
		}
	}
	return Undefined(), vm.TypeError("Cannot convert object to primitive value")
}

// convertList converts each value in place with the hint at the same position (HintDefault when hints is
// shorter), in order, so the first conversion that throws stops the rest.
func (vm *VM) convertList(hints []Hint, values []Value) error {
	for i, v := range values {
		if v.Kind != KindObj {
			continue
		}
		hint := HintDefault
		if i < len(hints) {
			hint = hints[i]
		}
		p, err := vm.ToPrimitive(v, hint)
		if err != nil {
			return err
		}
		values[i] = p
	}
	return nil
}

// ToString implements ECMAScript ToString.
func (vm *VM) ToString(v Value) (string, error) {
	switch v.Kind {
	case KindUndef, KindUninit:
		return "undefined", nil
	case KindNull:
		return "null", nil
	case KindBool:
		if v.Bool {
			return "true", nil
		}
		return "false", nil
	case KindNum:
		return NumberToString(v.Num), nil
	case KindStr:
		return v.Str, nil
	case KindBig:
		return bigText(v.Big), nil
	case KindSym:
		return "", vm.TypeError("Cannot convert a Symbol value to a string")
	default:
		if vm.IsOpaqueOperand(v) {
			return vm.builtinString(v), nil
		}
		p, err := vm.ToPrimitive(v, HintString)
		if err != nil {
			return "", err
		}
		return vm.ToString(p)
	}
}

// ToNumber implements ECMAScript ToNumber.
func (vm *VM) ToNumber(v Value) (float64, error) {
	switch v.Kind {
	case KindUndef, KindUninit:
		return math.NaN(), nil
	case KindNull:
		return 0, nil
	case KindBool:
		if v.Bool {
			return 1, nil
		}
		return 0, nil
	case KindNum:
		return v.Num, nil
	case KindStr:
		return StringToNumber(v.Str), nil
	case KindBig:
		return 0, vm.TypeError("Cannot convert a BigInt value to a number")
	case KindSym:
		return 0, vm.TypeError("Cannot convert a Symbol value to a number")
	default:
		if vm.IsOpaqueOperand(v) {
			return math.NaN(), nil
		}
		p, err := vm.ToPrimitive(v, HintNumber)
		if err != nil {
			return 0, err
		}
		return vm.ToNumber(p)
	}
}

// Truthy implements ECMAScript ToBoolean.
func (vm *VM) Truthy(v Value) bool {
	switch v.Kind {
	case KindBool:
		return v.Bool
	case KindNum:
		return v.Num != 0 && !math.IsNaN(v.Num)
	case KindStr:
		return v.Str != ""
	case KindBig:
		return v.Big.Sign() != 0
	case KindSym, KindObj:
		return true
	default:
		return false
	}
}

// builtinString converts v to a string without consulting the object's own methods.
func (vm *VM) builtinString(v Value) string {
	o := vm.objectOf(v)
	if o == nil {
		if v.Kind == KindSym {
			return "Symbol(" + v.Sym.Description + ")"
		}
		s, _ := vm.ToString(v)
		return s
	}
	switch o.Kind {
	case ObjArray:
		var b strings.Builder
		for i, item := range o.Items {
			if i > 0 {
				b.WriteByte(',')
			}
			if !item.IsNullish() {
				b.WriteString(vm.builtinString(item))
			}
		}
		return b.String()
	case ObjFunction:
		return "function " + o.Name + "() { [native code] }"
	case ObjRegExp:
		return "/" + o.RegExp.Source + "/" + o.RegExp.Flags
	case ObjPromise:
		return "[object Promise]"
	case ObjNamespace:
		return "[object Module]"
	case ObjDate:
		return NumberToString(o.Time)
	default:
		return "[object Object]"
	}
}

// builtinNumber converts v to a number without consulting the object's own methods.
func (vm *VM) builtinNumber(v Value) (float64, error) {
	o := vm.objectOf(v)
	if o == nil {
		return vm.ToNumber(v)
	}
	switch o.Kind {
	case ObjDate:
		return o.Time, nil
	case ObjNamespace:
		return math.NaN(), nil
	default:
		return StringToNumber(vm.builtinString(v)), nil
	}
}

// DescribeData names the kind of v for messages about values that are not data.
func (vm *VM) DescribeData(v Value) string {
	switch v.Kind {
	case KindNull:
		return "null"
	case KindUndef, KindUninit:
		return "undefined"
	case KindBool:
		return "a boolean"
	case KindNum:
		return "a number"
	case KindStr:
		return "a string"
	case KindSym:
		return "a symbol"
	case KindBig:
		return "a bigint"
	}
	o := vm.objectOf(v)
	if o == nil {
		return "a value"
	}
	switch o.Kind {
	case ObjArray:
		return "an array"
	case ObjDate:
		return "a Date"
	case ObjPromise:
		return "a Promise"
	case ObjFunction:
		return "a function"
	default:
		return "a data object"
	}
}

// arrayJoin joins the elements of an array with commas, as Array.prototype.toString does.
func (vm *VM) arrayJoin(this Value) (Value, error) {
	// Fall back to the default object string unless this is an array; join the
	// elements with commas, leaving nullish elements empty.
	o := vm.objectOf(this)
	if o == nil || o.Kind != ObjArray {
		return objectToString(vm, this, nil, 0)
	}
	var b strings.Builder
	for i, item := range o.Items {
		if i > 0 {
			b.WriteByte(',')
		}
		if item.IsNullish() {
			continue
		}
		s, err := vm.ToString(item)
		if err != nil {
			return Undefined(), err
		}
		b.WriteString(s)
	}
	return StringValue(b.String()), nil
}

// IterResult allocates an iterator result object { value, done }.
func (vm *VM) IterResult(value Value, done bool) Value {
	id := vm.NewObject()
	vm.Define(id, Key("value"), value)
	vm.Define(id, Key("done"), BoolValue(done))
	return ObjectValue(id)
}

// NewStringIterator returns an iterator over the code points of s; a lone surrogate is yielded on its own.
func (vm *VM) NewStringIterator(s string) Value {
	return ObjectValue(vm.Alloc(&Object{Kind: ObjStringIterator, Proto: vm.Realm.StringIteratorProto, iterText: s}))
}

// NewArrayIterator returns an iterator over the values of the array target.
func (vm *VM) NewArrayIterator(target ObjID) Value {
	return ObjectValue(vm.Alloc(&Object{Kind: ObjArrayIterator, Proto: vm.Realm.ArrayIteratorProto, iterTarget: target}))
}

// IsIterable reports whether v is a string or has a Symbol.iterator method.
func (vm *VM) IsIterable(v Value) bool {
	switch v.Kind {
	case KindStr:
		return true
	case KindObj:
		p, ok := vm.lookup(v.Obj, SymKey(SymbolIterator))
		return ok && (p.Getter.Kind == KindObj || !p.Value.IsNullish())
	default:
		return false
	}
}

// GetIterator returns the iterator of v through its Symbol.iterator method.
func (vm *VM) GetIterator(v Value) (Value, error) {
	// Strings iterate directly; otherwise call the Symbol.iterator method and
	// require an object result.
	if v.Kind == KindStr {
		return vm.NewStringIterator(v.Str), nil
	}
	method, err := vm.Get(v, SymKey(SymbolIterator))
	if err != nil {
		return Undefined(), err
	}
	if !vm.IsCallable(method) {
		return Undefined(), vm.notIterable(v)
	}
	it, err := vm.Call(method, v)
	if err != nil {
		return Undefined(), err
	}
	if it.Kind != KindObj {
		return Undefined(), vm.TypeError("Result of the Symbol.iterator method is not an object")
	}
	return it, nil
}

// notIterable is the error for a for...of source that is not iterable.
func (vm *VM) notIterable(v Value) error {
	return vm.InvalidData(fmt.Sprintf("for...of requires an iterable value, received %s.", vm.DescribeData(v)))
}

// Iterate calls each for every value v yields, closing the iterator when each fails or stops early.
func (vm *VM) Iterate(v Value, each func(Value) error) error {
	// Get the iterator and its next method, then step it until it is done, closing
	// it when each fails or stops early.
	if !vm.IsIterable(v) {
		return vm.notIterable(v)
	}
	it, err := vm.GetIterator(v)
	if err != nil {
		return err
	}
	next, err := vm.Get(it, Key("next"))
	if err != nil {
		return err
	}
	for {
		r, err := vm.Call(next, it)
		if err != nil {
			return err
		}
		if r.Kind != KindObj {
			return vm.TypeError("Iterator result is not an object")
		}
		done, err := vm.Get(r, Key("done"))
		if err != nil {
			return err
		}
		if vm.Truthy(done) {
			return nil
		}
		item, err := vm.Get(r, Key("value"))
		if err != nil {
			return err
		}
		if err := each(item); err != nil {
			vm.closeIterator(it)
			if errors.Is(err, errStopIteration) {
				return nil
			}
			return err
		}
	}
}

// closeIterator calls the iterator's return method, if any, ignoring its outcome.
func (vm *VM) closeIterator(it Value) {
	ret, err := vm.Get(it, Key("return"))
	if err == nil && vm.IsCallable(ret) {
		_, _ = vm.Call(ret, it)
	}
}
