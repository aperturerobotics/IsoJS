// Package object implements Object, Function, Error, Boolean, Symbol, JSON,
// console, and global numeric parsing built-ins.
package object

import (
	"math"
	"strconv"

	runtime "github.com/aperturerobotics/isojs/builtins/rt"
)

// Setup registers Object, Function, Error, Boolean, Symbol, JSON, console, and
// global parsing/numeric functions on vm.
func Setup(vm *runtime.VM) {
	// Register Object constructor, static methods, and prototype methods.
	op := vm.Realm.ObjectProto
	objCtor := vm.DefineCtor("Object", 1, objectCtor, op, runtime.UndefValue())
	registerObjectStatics(vm, objCtor)
	registerObjectProto(vm, op)

	// Register Function.prototype methods, restricted accessors, and constructor.
	fp := vm.Realm.FunctionProto
	vm.DefineMethod(fp, "toString", 0, functionToString)
	vm.DefineMethod(fp, "call", 1, functionCall)
	vm.DefineMethod(fp, "apply", 2, functionApply)
	vm.DefineMethod(fp, "bind", 1, functionBind)
	for _, name := range []string{"caller", "arguments"} {
		g := vm.NewNativeFn("get "+name, 0, restrictedAccessor, runtime.UndefValue())
		s := vm.NewNativeFn("set "+name, 1, restrictedAccessor, runtime.UndefValue())
		vm.Obj(fp).DefineAccessor(name, g, s, runtime.PropConfigurable)
	}
	vm.DefineCtor("Function", 1, functionCtor, fp, runtime.UndefValue())

	// Register Error constructors, Boolean, Symbol, JSON, console, and globals.
	registerErrors(vm)
	registerBooleanAndSymbol(vm)
	registerJSON(vm)
	registerConsole(vm)
	registerGlobals(vm)
}

func registerObjectStatics(vm *runtime.VM, ctor runtime.Id) {
	// Bind Object static utility methods.
	vm.DefineMethod(ctor, "keys", 1, objectKeys)
	vm.DefineMethod(ctor, "values", 1, objectValues)
	vm.DefineMethod(ctor, "entries", 1, objectEntries)
	vm.DefineMethod(ctor, "fromEntries", 1, objectFromEntries)
	vm.DefineMethod(ctor, "hasOwn", 2, objectHasOwn)
	vm.DefineMethod(ctor, "is", 2, objectIs)
	vm.DefineMethod(ctor, "assign", 2, objectAssign)

	// Install the integrity and extensibility statics.
	vm.DefineMethod(ctor, "freeze", 1, objectFreeze)
	vm.DefineMethod(ctor, "seal", 1, objectSeal)
	vm.DefineMethod(ctor, "preventExtensions", 1, objectPreventExtensions)
	vm.DefineMethod(ctor, "isFrozen", 1, objectIsFrozen)
	vm.DefineMethod(ctor, "isSealed", 1, objectIsSealed)
	vm.DefineMethod(ctor, "isExtensible", 1, objectIsExtensible)

	// Install the prototype and property descriptor statics.
	vm.DefineMethod(ctor, "getPrototypeOf", 1, objectGetPrototypeOf)
	vm.DefineMethod(ctor, "create", 2, objectCreate)
	vm.DefineMethod(ctor, "defineProperty", 3, objectDefineProperty)
	vm.DefineMethod(ctor, "defineProperties", 2, objectDefineProperties)
	vm.DefineMethod(ctor, "getOwnPropertyDescriptor", 2, objectGetOwnPropertyDescriptor)
	vm.DefineMethod(ctor, "getOwnPropertyDescriptors", 1, objectGetOwnPropertyDescriptors)
	vm.DefineMethod(ctor, "getOwnPropertyNames", 1, objectGetOwnPropertyNames)
}

func registerObjectProto(vm *runtime.VM, op runtime.Id) {
	// Bind Object.prototype methods.
	vm.DefineMethod(op, "hasOwnProperty", 1, protoHasOwnProperty)
	vm.DefineMethod(op, "isPrototypeOf", 1, protoIsPrototypeOf)
	vm.DefineMethod(op, "propertyIsEnumerable", 1, protoPropertyIsEnumerable)
	vm.DefineMethod(op, "toString", 0, protoToString)
	vm.DefineMethod(op, "toLocaleString", 0, protoToLocaleString)
	vm.DefineMethod(op, "valueOf", 0, protoValueOf)
}

func registerErrors(vm *runtime.VM) {
	// Register built-in Error hierarchy constructors and Error.prototype.toString.
	specs := []struct {
		name  string
		proto runtime.Id
	}{
		{"Error", vm.Realm.ErrorProto},
		{"TypeError", vm.Realm.TypeErrorProto},
		{"RangeError", vm.Realm.RangeErrorProto},
		{"SyntaxError", vm.Realm.SyntaxErrorProto},
		{"ReferenceError", vm.Realm.ReferenceErrorProto},
		{"AggregateError", vm.Realm.AggregateErrorProto},
		{"URIError", vm.Realm.URIErrorProto},
	}
	evalProto := vm.Alloc(vm.Realm.ErrorProto, runtime.ObjPlain)
	specs = append(specs, struct {
		name  string
		proto runtime.Id
	}{"EvalError", evalProto})

	// Create each error constructor and link subclasses to the base Error constructor.
	var baseCtor runtime.Id
	for _, s := range specs {
		vm.Obj(s.proto).SetOwn("name", runtime.StrValue(s.name), runtime.PropHidden)
		vm.Obj(s.proto).SetOwn("message", runtime.StrValue(""), runtime.PropHidden)
		ctorFn := errorCtor
		ctorLen := 1
		if s.name == "AggregateError" {
			ctorFn = aggregateErrorCtor
			ctorLen = 2
		}
		c := vm.DefineCtor(s.name, ctorLen, ctorFn, s.proto, runtime.ObjValue(s.proto))
		if s.name == "Error" {
			baseCtor = c
			vm.DefineMethod(c, "isError", 1, errorIsError)
		} else {
			vm.Obj(c).Proto = baseCtor
		}
	}
	vm.DefineMethod(vm.Realm.ErrorProto, "toString", 0, errorToString)
}

func registerBooleanAndSymbol(vm *runtime.VM) {
	// Register Boolean constructor and prototype methods.
	bp := vm.Realm.BooleanProto
	vm.DefineCtor("Boolean", 1, booleanCtor, bp, runtime.UndefValue())
	vm.DefineMethod(bp, "toString", 0, booleanToString)
	vm.DefineMethod(bp, "valueOf", 0, booleanValueOf)

	// Register Symbol function, well-known symbols, and prototype methods.
	sp := vm.Realm.SymbolProto
	symVal := vm.NewNativeFn("Symbol", 0, symbolCtor, runtime.UndefValue())
	symID := symVal.Obj
	vm.Obj(symID).SetOwn("prototype", runtime.ObjValue(sp), runtime.PropFixed)
	vm.Obj(sp).SetOwn("constructor", symVal, runtime.PropHidden)
	vm.DefineConstant(symID, "iterator", runtime.SymValue(runtime.SymIterator))
	vm.DefineConstant(symID, "asyncIterator", runtime.SymValue(runtime.SymAsyncIterator))
	vm.DefineConstant(symID, "toStringTag", runtime.SymValue(runtime.SymToStringTag))

	// Install Symbol.prototype.toString and publish the Symbol global.
	vm.DefineMethod(sp, "toString", 0, symbolToString)
	vm.DefineGlobal("Symbol", symVal)
}

func registerJSON(vm *runtime.VM) {
	// Register the JSON namespace object with parse and stringify.
	j := vm.NewPlainObject()
	vm.Realm.JSONObj = j
	vm.DefineMethod(j, "parse", 2, jsonParse)
	vm.DefineMethod(j, "stringify", 3, jsonStringify)
	vm.DefineGlobal("JSON", runtime.ObjValue(j))
}

// TagOf returns the intrinsic Object.prototype.toString tag for v based on its runtime kind.
func TagOf(vm *runtime.VM, v runtime.Value) string {
	switch v.Kind {
	case runtime.KindUndef, runtime.KindUninit:
		return "Undefined"
	case runtime.KindNull:
		return "Null"
	case runtime.KindNum:
		return "Number"
	case runtime.KindStr:
		return "String"
	case runtime.KindBool:
		return "Boolean"
	case runtime.KindSym:
		return "Symbol"
	case runtime.KindBig:
		return "BigInt"
	case runtime.KindObj:
		return objectKindTag(vm, v.Obj)
	default:
		return "Object"
	}
}

func objectKindTag(vm *runtime.VM, id runtime.Id) string {
	// Map internal object kinds to their ECMAScript intrinsic tag names.
	o := vm.Obj(id)
	if o == nil {
		return "Object"
	}
	switch o.Kind {
	case runtime.ObjArray:
		return "Array"
	case runtime.ObjArguments:
		return "Arguments"
	case runtime.ObjFunction, runtime.ObjBound:
		return "Function"
	case runtime.ObjError:
		return "Error"
	case runtime.ObjPromise:
		return "Promise"
	case runtime.ObjMap:
		return "Map"
	case runtime.ObjSet:
		return "Set"
	case runtime.ObjGenerator, runtime.ObjIterHelper:
		return "Generator"
	case runtime.ObjArrayIter:
		return "Array Iterator"
	case runtime.ObjMapIter:
		if t := vm.Obj(o.IterTarget); t != nil && t.Kind == runtime.ObjSet {
			return "Set Iterator"
		}
		return "Map Iterator"
	case runtime.ObjStrIter:
		return "String Iterator"
	case runtime.ObjRegExp:
		return "RegExp"
	case runtime.ObjDate:
		return "Date"
	case runtime.ObjBytes:
		if o.BytesData != nil {
			return o.BytesData.Elem.Name()
		}
		return "Object"
	case runtime.ObjWeakMap:
		return "WeakMap"
	case runtime.ObjWeakSet:
		return "WeakSet"
	case runtime.ObjURL:
		return "URL"
	case runtime.ObjSearchParams:
		return "URLSearchParams"
	case runtime.ObjHeaders:
		return "Headers"
	case runtime.ObjExoticIter:
		if t := vm.Obj(o.IterTarget); t != nil {
			switch t.Kind {
			case runtime.ObjBytes:
				return "Array Iterator"
			case runtime.ObjSearchParams:
				return "URLSearchParams Iterator"
			case runtime.ObjHeaders:
				return "Headers Iterator"
			}
		}
		return "Iterator"
	default:
		return "Object"
	}
}

// ClassTag returns the tag reported by Object.prototype.toString, checking
// well-known namespace prototypes (Math, JSON, Crypto, TextEncoder, TextDecoder)
// and async/generator function flavors before falling back to TagOf.
func ClassTag(vm *runtime.VM, v runtime.Value) string {
	// Report the primitive tag for non-object values.
	if !v.IsObj() {
		return TagOf(vm, v)
	}

	// Walk the prototype chain for well-known tagged built-in prototypes.
	cur := v.Obj
	for cur != 0 {
		switch cur {
		case vm.Realm.MathObj:
			if cur != 0 {
				return "Math"
			}
		case vm.Realm.JSONObj:
			if cur != 0 {
				return "JSON"
			}
		case vm.Realm.CryptoObj:
			if cur != 0 {
				return "Crypto"
			}
		case vm.Realm.TextEncoderProto:
			if cur != 0 {
				return "TextEncoder"
			}
		case vm.Realm.TextDecoderProto:
			if cur != 0 {
				return "TextDecoder"
			}
		}
		o := vm.Obj(cur)
		if o == nil {
			break
		}
		cur = o.Proto
	}

	// Distinguish async and generator functions from plain functions.
	o := vm.Obj(v.Obj)
	if o != nil && o.Kind == runtime.ObjFunction {
		switch {
		case o.IsGen && o.IsAsync:
			return "AsyncGeneratorFunction"
		case o.IsGen:
			return "GeneratorFunction"
		case o.IsAsync:
			return "AsyncFunction"
		default:
			return "Function"
		}
	}
	return TagOf(vm, v)
}

// ArrayLike converts an array or array-like object into a slice of element values.
func ArrayLike(vm *runtime.VM, v runtime.Value) ([]runtime.Value, error) {
	// Treat non-object values as having no array-like elements.
	if !v.IsObj() {
		return nil, nil
	}
	o := vm.Obj(v.Obj)
	if o == nil {
		return nil, nil
	}
	if o.Kind == runtime.ObjArray {
		out := make([]runtime.Value, len(o.ArrayItems))
		copy(out, o.ArrayItems)
		return out, nil
	}

	// Read length and copy indexed elements up to MaxArrayLen.
	lenVal, err := vm.GetProp(v.Obj, "length")
	if err != nil {
		return nil, err
	}
	nFloat, err := runtime.NumberOf(lenVal)
	if err != nil {
		return nil, err
	}
	n := int(math.Min(math.Max(runtime.ToInteger(nFloat), 0), float64(runtime.MaxArrayLen)))
	out := make([]runtime.Value, n)
	for i := 0; i < n; i++ {
		elem, err := vm.GetProp(v.Obj, strconv.Itoa(i))
		if err != nil {
			return nil, err
		}
		out[i] = elem
	}
	return out, nil
}

func objectCtor(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Return a new plain object for null/undefined, or the object itself when already an object.
	v := runtime.Arg(args, 0)
	if v.IsNullish() {
		return runtime.ObjValue(vm.NewPlainObject()), nil
	}
	if v.IsObj() {
		return v, nil
	}
	return runtime.ObjValue(vm.NewPlainObject()), nil
}

func ownEnumerableEntries(vm *runtime.VM, label string, v runtime.Value) ([]runtime.Property, error) {
	// Reject null and undefined before enumerating own properties.
	if v.IsNullish() {
		return nil, vm.TypeError("Cannot convert undefined or null to object in " + label)
	}
	if v.Kind == runtime.KindStr {
		// Strings expose UTF-16 code unit indices as own enumerable properties.
		runes := []rune(v.Str)
		out := make([]runtime.Property, len(runes))
		for i, r := range runes {
			out[i] = runtime.Property{Key: strconv.Itoa(i), Value: runtime.StrValue(string(r)), Flags: runtime.PropEnumerable}
		}
		return out, nil
	}
	if !v.IsObj() {
		return nil, nil
	}
	o := vm.Obj(v.Obj)
	var out []runtime.Property
	if o.Kind == runtime.ObjArray {
		for i, item := range o.ArrayItems {
			out = append(out, runtime.Property{Key: strconv.Itoa(i), Value: item, Flags: runtime.PropDefault})
		}
	}
	for _, p := range o.Props {
		if p.Flags&runtime.PropEnumerable == 0 {
			continue
		}
		val := p.Value
		if p.Flags&runtime.PropAccessor != 0 {
			var err error
			val, err = vm.GetProp(v.Obj, p.Key)
			if err != nil {
				return nil, err
			}
		}
		out = append(out, runtime.Property{Key: p.Key, Value: val, Flags: p.Flags})
	}
	return out, nil
}

func objectKeys(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Collect own enumerable property keys in definition order.
	entries, err := ownEnumerableEntries(vm, "Object.keys", runtime.Arg(args, 0))
	if err != nil {
		return runtime.UndefValue(), err
	}
	keys := make([]runtime.Value, len(entries))
	for i, e := range entries {
		keys[i] = runtime.StrValue(e.Key)
	}
	return vm.NewArray(keys), nil
}

func objectValues(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Collect own enumerable property values in definition order.
	entries, err := ownEnumerableEntries(vm, "Object.values", runtime.Arg(args, 0))
	if err != nil {
		return runtime.UndefValue(), err
	}
	vals := make([]runtime.Value, len(entries))
	for i, e := range entries {
		vals[i] = e.Value
	}
	return vm.NewArray(vals), nil
}

func objectEntries(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Collect [key, value] pairs for all own enumerable properties.
	entries, err := ownEnumerableEntries(vm, "Object.entries", runtime.Arg(args, 0))
	if err != nil {
		return runtime.UndefValue(), err
	}
	pairs := make([]runtime.Value, len(entries))
	for i, e := range entries {
		pairs[i] = vm.NewArray([]runtime.Value{runtime.StrValue(e.Key), e.Value})
	}
	return vm.NewArray(pairs), nil
}

func objectFromEntries(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Construct a plain object from an iterable/array of [key, value] pairs.
	src := runtime.Arg(args, 0)
	if src.IsNullish() {
		return runtime.UndefValue(), vm.TypeError("Object.fromEntries requires an iterable")
	}
	items, err := ArrayLike(vm, src)
	if err != nil {
		return runtime.UndefValue(), err
	}
	dst := vm.NewPlainObject()
	for _, entry := range items {
		if !entry.IsObj() {
			return runtime.UndefValue(), vm.TypeError("Iterator value is not an entry object")
		}
		kVal, err := vm.GetProp(entry.Obj, "0")
		if err != nil {
			return runtime.UndefValue(), err
		}
		vVal, err := vm.GetProp(entry.Obj, "1")
		if err != nil {
			return runtime.UndefValue(), err
		}
		kStr, err := runtime.StringOf(kVal)
		if err != nil {
			return runtime.UndefValue(), err
		}
		vm.Obj(dst).SetOwn(kStr, vVal, runtime.PropDefault)
	}
	return runtime.ObjValue(dst), nil
}

func objectHasOwn(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Check whether the target has an own property with the coerced key.
	target := runtime.Arg(args, 0)
	if target.IsNullish() {
		return runtime.UndefValue(), vm.TypeError("Cannot convert undefined or null to object")
	}
	key, err := runtime.StringOf(runtime.Arg(args, 1))
	if err != nil {
		return runtime.UndefValue(), err
	}
	return runtime.BoolValue(hasOwnKey(vm, target, key)), nil
}

func hasOwnKey(vm *runtime.VM, target runtime.Value, key string) bool {
	// Expose length and indexed code units of strings as own keys.
	if target.Kind == runtime.KindStr {
		if key == "length" {
			return true
		}
		idx, err := strconv.Atoi(key)
		return err == nil && idx >= 0 && idx < len([]rune(target.Str))
	}
	if !target.IsObj() {
		return false
	}
	o := vm.Obj(target.Obj)
	if o.Kind == runtime.ObjArray {
		if key == "length" {
			return true
		}
		if idx, err := strconv.Atoi(key); err == nil && idx >= 0 && idx < len(o.ArrayItems) {
			return true
		}
	}
	_, ok := o.GetOwn(key)
	return ok
}

func objectIs(_ *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	return runtime.BoolValue(runtime.SameValue(runtime.Arg(args, 0), runtime.Arg(args, 1))), nil
}

func objectAssign(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Copy own enumerable properties from each non-nullish source onto target.
	target := runtime.Arg(args, 0)
	if target.IsNullish() || !target.IsObj() {
		return runtime.UndefValue(), vm.TypeError("Cannot convert undefined or null to object")
	}
	for i := 1; i < len(args); i++ {
		if args[i].IsNullish() {
			continue
		}
		entries, err := ownEnumerableEntries(vm, "Object.assign", args[i])
		if err != nil {
			return runtime.UndefValue(), err
		}
		for _, e := range entries {
			if err := vm.SetProp(target.Obj, e.Key, e.Value); err != nil {
				return runtime.UndefValue(), err
			}
		}
	}
	return target, nil
}

func objectFreeze(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Mark an object frozen, sealed, non-extensible, and its own properties non-writable/non-configurable.
	v := runtime.Arg(args, 0)
	if v.IsObj() {
		o := vm.Obj(v.Obj)
		o.Flags |= runtime.ObjFrozen | runtime.ObjSealed | runtime.ObjNonExtensible
		for i := range o.Props {
			o.Props[i].Flags &^= runtime.PropWritable | runtime.PropConfigurable
		}
	}
	return v, nil
}

func objectSeal(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Mark an object sealed and non-extensible, making all own properties non-configurable.
	v := runtime.Arg(args, 0)
	if v.IsObj() {
		o := vm.Obj(v.Obj)
		o.Flags |= runtime.ObjSealed | runtime.ObjNonExtensible
		for i := range o.Props {
			o.Props[i].Flags &^= runtime.PropConfigurable
		}
	}
	return v, nil
}

func objectPreventExtensions(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	v := runtime.Arg(args, 0)
	if v.IsObj() {
		vm.Obj(v.Obj).Flags |= runtime.ObjNonExtensible
	}
	return v, nil
}

func objectIsFrozen(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	v := runtime.Arg(args, 0)
	if !v.IsObj() {
		return runtime.BoolValue(true), nil
	}
	return runtime.BoolValue(vm.Obj(v.Obj).Flags&runtime.ObjFrozen != 0), nil
}

func objectIsSealed(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	v := runtime.Arg(args, 0)
	if !v.IsObj() {
		return runtime.BoolValue(true), nil
	}
	return runtime.BoolValue(vm.Obj(v.Obj).Flags&runtime.ObjSealed != 0), nil
}

func objectIsExtensible(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	v := runtime.Arg(args, 0)
	if !v.IsObj() {
		return runtime.BoolValue(false), nil
	}
	return runtime.BoolValue(vm.Obj(v.Obj).Flags&runtime.ObjNonExtensible == 0), nil
}

func objectGetPrototypeOf(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Reject null and undefined before reading the prototype.
	v := runtime.Arg(args, 0)
	if v.IsNullish() {
		return runtime.UndefValue(), vm.TypeError("Cannot convert undefined or null to object")
	}
	if !v.IsObj() {
		return runtime.ObjValue(vm.Realm.ObjectProto), nil
	}
	p := vm.Obj(v.Obj).Proto
	if p == 0 {
		return runtime.NullValue(), nil
	}
	return runtime.ObjValue(p), nil
}

func objectCreate(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Allocate a new object with the specified prototype and optional property descriptors.
	protoVal := runtime.Arg(args, 0)
	var proto runtime.Id
	if protoVal.IsObj() {
		proto = protoVal.Obj
	} else if !protoVal.IsNull() {
		return runtime.UndefValue(), vm.TypeError("Object prototype may only be an Object or null")
	}
	id := vm.Alloc(proto, runtime.ObjPlain)
	if props := runtime.Arg(args, 1); !props.IsUndef() {
		if _, err := definePropertiesOn(vm, id, props); err != nil {
			return runtime.UndefValue(), err
		}
	}
	return runtime.ObjValue(id), nil
}

func definePropertyOn(vm *runtime.VM, id runtime.Id, key string, descVal runtime.Value) error {
	// Require a descriptor object and derive its enumerable and configurable flags.
	if !descVal.IsObj() {
		return vm.TypeError("Property description must be an object")
	}
	o := vm.Obj(id)
	d := vm.Obj(descVal.Obj)
	_, hasGet := d.GetOwn("get")
	_, hasSet := d.GetOwn("set")
	var flags runtime.PropFlags
	if p, ok := d.GetOwn("enumerable"); ok && p.Value.Truthy() {
		flags |= runtime.PropEnumerable
	}
	if p, ok := d.GetOwn("configurable"); ok && p.Value.Truthy() {
		flags |= runtime.PropConfigurable
	}

	// Define an accessor when a getter or setter is present, otherwise a data property.
	if hasGet || hasSet {
		getV, _ := vm.GetProp(descVal.Obj, "get")
		setV, _ := vm.GetProp(descVal.Obj, "set")
		o.DefineAccessor(key, getV, setV, flags)
		return nil
	}
	if p, ok := d.GetOwn("writable"); ok && p.Value.Truthy() {
		flags |= runtime.PropWritable
	}
	val, _ := vm.GetProp(descVal.Obj, "value")
	if _, exists := o.GetOwn(key); !exists && o.Flags&runtime.ObjNonExtensible != 0 {
		return vm.TypeError("Cannot define property " + key + ", object is not extensible")
	}
	o.SetOwn(key, val, flags)
	return nil
}

func definePropertiesOn(vm *runtime.VM, id runtime.Id, props runtime.Value) (runtime.Value, error) {
	entries, err := ownEnumerableEntries(vm, "Object.defineProperties", props)
	if err != nil {
		return runtime.UndefValue(), err
	}
	for _, e := range entries {
		if err := definePropertyOn(vm, id, e.Key, e.Value); err != nil {
			return runtime.UndefValue(), err
		}
	}
	return runtime.ObjValue(id), nil
}

func objectDefineProperty(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Validate target and apply a single property descriptor.
	target := runtime.Arg(args, 0)
	if !target.IsObj() {
		return runtime.UndefValue(), vm.TypeError("Object.defineProperty called on non-object")
	}
	key, err := runtime.StringOf(runtime.Arg(args, 1))
	if err != nil {
		return runtime.UndefValue(), err
	}
	if err := definePropertyOn(vm, target.Obj, key, runtime.Arg(args, 2)); err != nil {
		return runtime.UndefValue(), err
	}
	return target, nil
}

func objectDefineProperties(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	target := runtime.Arg(args, 0)
	if !target.IsObj() {
		return runtime.UndefValue(), vm.TypeError("Object.defineProperties called on non-object")
	}
	return definePropertiesOn(vm, target.Obj, runtime.Arg(args, 1))
}

func descriptorObject(vm *runtime.VM, p runtime.Property) runtime.Value {
	// Materialize an ECMAScript property descriptor object from an internal Property slot.
	id := vm.NewPlainObject()
	o := vm.Obj(id)
	if p.Flags&runtime.PropAccessor != 0 {
		o.SetOwn("get", p.Get, runtime.PropDefault)
		o.SetOwn("set", p.Set, runtime.PropDefault)
	} else {
		o.SetOwn("value", p.Value, runtime.PropDefault)
		o.SetOwn("writable", runtime.BoolValue(p.Flags&runtime.PropWritable != 0), runtime.PropDefault)
	}
	o.SetOwn("enumerable", runtime.BoolValue(p.Flags&runtime.PropEnumerable != 0), runtime.PropDefault)
	o.SetOwn("configurable", runtime.BoolValue(p.Flags&runtime.PropConfigurable != 0), runtime.PropDefault)
	return runtime.ObjValue(id)
}

func objectGetOwnPropertyDescriptor(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Reject null and undefined and convert the property key.
	target := runtime.Arg(args, 0)
	if target.IsNullish() {
		return runtime.UndefValue(), vm.TypeError("Cannot convert undefined or null to object")
	}
	key, err := runtime.StringOf(runtime.Arg(args, 1))
	if err != nil {
		return runtime.UndefValue(), err
	}
	if !target.IsObj() {
		return runtime.UndefValue(), nil
	}
	p, ok := vm.Obj(target.Obj).GetOwn(key)
	if !ok {
		return runtime.UndefValue(), nil
	}
	return descriptorObject(vm, p), nil
}

func objectGetOwnPropertyDescriptors(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Build an object mapping every own property key to its descriptor object.
	target := runtime.Arg(args, 0)
	if target.IsNullish() {
		return runtime.UndefValue(), vm.TypeError("Cannot convert undefined or null to object")
	}
	out := vm.NewPlainObject()
	if target.IsObj() {
		for _, p := range vm.Obj(target.Obj).Props {
			vm.Obj(out).SetOwn(p.Key, descriptorObject(vm, p), runtime.PropDefault)
		}
	}
	return runtime.ObjValue(out), nil
}

func objectGetOwnPropertyNames(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Return all own string property keys (including non-enumerable properties).
	target := runtime.Arg(args, 0)
	if target.IsNullish() {
		return runtime.UndefValue(), vm.TypeError("Cannot convert undefined or null to object")
	}
	var names []runtime.Value
	if target.IsObj() {
		o := vm.Obj(target.Obj)
		if o.Kind == runtime.ObjArray {
			for i := range o.ArrayItems {
				names = append(names, runtime.StrValue(strconv.Itoa(i)))
			}
			names = append(names, runtime.StrValue("length"))
		}
		for _, p := range o.Props {
			names = append(names, runtime.StrValue(p.Key))
		}
	}
	return vm.NewArray(names), nil
}

func protoHasOwnProperty(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	if this.IsNullish() {
		return runtime.UndefValue(), vm.TypeError("Cannot convert undefined or null to object")
	}
	key, err := runtime.StringOf(runtime.Arg(args, 0))
	if err != nil {
		return runtime.UndefValue(), err
	}
	return runtime.BoolValue(hasOwnKey(vm, this, key)), nil
}

func protoIsPrototypeOf(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Walk the argument's prototype chain to check whether this appears as a prototype.
	if this.IsNullish() {
		return runtime.UndefValue(), vm.TypeError("Cannot convert undefined or null to object")
	}
	v := runtime.Arg(args, 0)
	if !this.IsObj() || !v.IsObj() {
		return runtime.BoolValue(false), nil
	}
	cur := vm.Obj(v.Obj).Proto
	for cur != 0 {
		if cur == this.Obj {
			return runtime.BoolValue(true), nil
		}
		cur = vm.Obj(cur).Proto
	}
	return runtime.BoolValue(false), nil
}

func protoPropertyIsEnumerable(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Reject a null receiver and convert the property key.
	if this.IsNullish() {
		return runtime.UndefValue(), vm.TypeError("Cannot convert undefined or null to object")
	}
	key, err := runtime.StringOf(runtime.Arg(args, 0))
	if err != nil {
		return runtime.UndefValue(), err
	}
	if !this.IsObj() {
		return runtime.BoolValue(false), nil
	}
	p, ok := vm.Obj(this.Obj).GetOwn(key)
	return runtime.BoolValue(ok && p.Flags&runtime.PropEnumerable != 0), nil
}

func protoToString(vm *runtime.VM, this runtime.Value, _ []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	return runtime.StrValue("[object " + ClassTag(vm, this) + "]"), nil
}

func protoToLocaleString(vm *runtime.VM, this runtime.Value, _ []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	return protoToString(vm, this, nil, 0)
}

func protoValueOf(vm *runtime.VM, this runtime.Value, _ []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	if this.IsNullish() {
		return runtime.UndefValue(), vm.TypeError("Cannot convert undefined or null to object")
	}
	return this, nil
}

// ---------- Function.prototype ----------

func restrictedAccessor(vm *runtime.VM, _ runtime.Value, _ []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	return runtime.UndefValue(), vm.TypeError("'caller' and 'arguments' are restricted function properties and cannot be accessed in this context.")
}

func functionCtor(vm *runtime.VM, _ runtime.Value, _ []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	return runtime.UndefValue(), vm.TypeError("Dynamic Function construction is not supported")
}

func functionToString(vm *runtime.VM, this runtime.Value, _ []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	if !this.IsObj() {
		return runtime.UndefValue(), vm.TypeError("Function.prototype.toString requires a Function")
	}
	o := vm.Obj(this.Obj)
	if o.Kind != runtime.ObjFunction && o.Kind != runtime.ObjBound {
		return runtime.UndefValue(), vm.TypeError("Function.prototype.toString requires a Function")
	}
	return runtime.StrValue("function " + o.FnName + "() { [native code] }"), nil
}

func functionCall(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	thisArg := runtime.Arg(args, 0)
	var rest []runtime.Value
	if len(args) > 1 {
		rest = args[1:]
	}
	return vm.Call(this, thisArg, rest)
}

func functionApply(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Read thisArg and argArray where a nullish array means no arguments.
	thisArg := runtime.Arg(args, 0)
	argArray := runtime.Arg(args, 1)
	if argArray.IsNullish() {
		return vm.Call(this, thisArg, nil)
	}
	callArgs, err := ArrayLike(vm, argArray)
	if err != nil {
		return runtime.UndefValue(), err
	}
	return vm.Call(this, thisArg, callArgs)
}

func functionBind(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Create a bound function object preserving bound this, prefix arguments, name, and length.
	if !this.IsObj() {
		return runtime.UndefValue(), vm.TypeError("Function.prototype.bind requires a Function")
	}
	target := vm.Obj(this.Obj)
	if target.Kind != runtime.ObjFunction && target.Kind != runtime.ObjBound {
		return runtime.UndefValue(), vm.TypeError("Function.prototype.bind requires a Function")
	}

	// Capture the bound this value and arguments.
	thisArg := runtime.Arg(args, 0)
	var rest []runtime.Value
	if len(args) > 1 {
		rest = append([]runtime.Value(nil), args[1:]...)
	}

	// Allocate the bound function and copy its target, this value and arguments.
	id := vm.Alloc(vm.Realm.FunctionProto, runtime.ObjBound)
	b := vm.Obj(id)
	b.BoundFn = this.Obj
	b.BoundThis = thisArg
	b.BoundArgs = rest
	b.FnName = "bound " + target.FnName

	// Derive the bound length and publish the name and length properties.
	rem := target.FnLen - len(rest)
	if rem < 0 {
		rem = 0
	}
	b.FnLen = rem
	b.SetOwn("name", runtime.StrValue(b.FnName), runtime.PropConfigurable)
	b.SetOwn("length", runtime.NumValue(float64(rem)), runtime.PropConfigurable)
	return runtime.ObjValue(id), nil
}

// ---------- Error, Boolean, Symbol, JSON ----------

func errorCtor(vm *runtime.VM, _ runtime.Value, args []runtime.Value, callee runtime.Id) (runtime.Value, error) {
	// Instantiate an Error object using the callee's prototype data.
	proto := vm.Obj(callee).NativeData.Obj
	if proto == 0 {
		proto = vm.Realm.ErrorProto
	}
	id := vm.Alloc(proto, runtime.ObjError)
	o := vm.Obj(id)
	nameVal, _ := vm.GetProp(proto, "name")
	o.ErrorName = nameVal.Str

	// Attach optional message and cause properties.
	if msg := runtime.Arg(args, 0); !msg.IsUndef() {
		s, err := runtime.StringOf(msg)
		if err != nil {
			return runtime.UndefValue(), err
		}
		o.ErrorMsg = s
		o.SetOwn("message", runtime.StrValue(s), runtime.PropHidden)
	}
	if err := attachErrorCause(vm, o, runtime.Arg(args, 1)); err != nil {
		return runtime.UndefValue(), err
	}
	return runtime.ObjValue(id), nil
}

func aggregateErrorCtor(vm *runtime.VM, _ runtime.Value, args []runtime.Value, callee runtime.Id) (runtime.Value, error) {
	// Instantiate an AggregateError(errors, message, options) with a hidden errors array.
	proto := vm.Obj(callee).NativeData.Obj
	if proto == 0 {
		proto = vm.Realm.AggregateErrorProto
	}
	id := vm.Alloc(proto, runtime.ObjError)
	o := vm.Obj(id)
	o.ErrorName = "AggregateError"
	if msg := runtime.Arg(args, 1); !msg.IsUndef() {
		s, err := runtime.StringOf(msg)
		if err != nil {
			return runtime.UndefValue(), err
		}
		o.ErrorMsg = s
		o.SetOwn("message", runtime.StrValue(s), runtime.PropHidden)
	}
	if err := attachErrorCause(vm, o, runtime.Arg(args, 2)); err != nil {
		return runtime.UndefValue(), err
	}

	// Collect errors from the first argument.
	src := runtime.Arg(args, 0)
	if !src.IsObj() {
		return runtime.UndefValue(), vm.TypeError("AggregateError requires an iterable errors argument")
	}
	items, err := ArrayLike(vm, src)
	if err != nil {
		return runtime.UndefValue(), err
	}
	o.SetOwn("errors", vm.NewArray(items), runtime.PropHidden)
	return runtime.ObjValue(id), nil
}

func attachErrorCause(vm *runtime.VM, o *runtime.Object, opts runtime.Value) error {
	if !opts.IsObj() {
		return nil
	}
	if _, ok := vm.Obj(opts.Obj).GetOwn("cause"); ok {
		cause, err := vm.GetProp(opts.Obj, "cause")
		if err != nil {
			return err
		}
		o.SetOwn("cause", cause, runtime.PropHidden)
	}
	return nil
}

func errorIsError(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	v := runtime.Arg(args, 0)
	return runtime.BoolValue(v.IsObj() && vm.Obj(v.Obj).Kind == runtime.ObjError), nil
}

func errorToString(vm *runtime.VM, this runtime.Value, _ []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Require an object receiver and read its name, defaulting to Error.
	if !this.IsObj() {
		return runtime.UndefValue(), vm.TypeError("Error.prototype.toString requires an object")
	}
	nameV, err := vm.GetProp(this.Obj, "name")
	if err != nil {
		return runtime.UndefValue(), err
	}
	name := "Error"
	if !nameV.IsUndef() {
		name, err = runtime.StringOf(nameV)
		if err != nil {
			return runtime.UndefValue(), err
		}
	}

	// Read the message, defaulting to the empty string.
	msgV, err := vm.GetProp(this.Obj, "message")
	if err != nil {
		return runtime.UndefValue(), err
	}
	msg := ""
	if !msgV.IsUndef() {
		msg, err = runtime.StringOf(msgV)
		if err != nil {
			return runtime.UndefValue(), err
		}
	}

	// Join the name and message, omitting an empty part.
	if name == "" {
		return runtime.StrValue(msg), nil
	}
	if msg == "" {
		return runtime.StrValue(name), nil
	}
	return runtime.StrValue(name + ": " + msg), nil
}

func booleanCtor(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	b := runtime.Arg(args, 0).Truthy()
	if this.Kind == runtime.KindUninit {
		id := vm.Alloc(vm.Realm.BooleanProto, runtime.ObjBoolean)
		vm.Obj(id).PrimVal = runtime.BoolValue(b)
		return runtime.ObjValue(id), nil
	}
	return runtime.BoolValue(b), nil
}

func booleanPrimitive(vm *runtime.VM, this runtime.Value) (bool, error) {
	if this.Kind == runtime.KindBool {
		return this.Bool, nil
	}
	if this.IsObj() && vm.Obj(this.Obj).Kind == runtime.ObjBoolean {
		return vm.Obj(this.Obj).PrimVal.Bool, nil
	}
	return false, vm.TypeError("Boolean.prototype method requires a Boolean")
}

func booleanToString(vm *runtime.VM, this runtime.Value, _ []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	b, err := booleanPrimitive(vm, this)
	if err != nil {
		return runtime.UndefValue(), err
	}
	if b {
		return runtime.StrValue("true"), nil
	}
	return runtime.StrValue("false"), nil
}

func booleanValueOf(vm *runtime.VM, this runtime.Value, _ []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	b, err := booleanPrimitive(vm, this)
	if err != nil {
		return runtime.UndefValue(), err
	}
	return runtime.BoolValue(b), nil
}

func symbolCtor(vm *runtime.VM, this runtime.Value, _ []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	if this.Kind == runtime.KindUninit {
		return runtime.UndefValue(), vm.TypeError("Symbol is not a constructor")
	}
	vm.NextSym++
	return runtime.SymValue(vm.NextSym), nil
}

func symbolToString(vm *runtime.VM, this runtime.Value, _ []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	if this.Kind != runtime.KindSym {
		return runtime.UndefValue(), vm.TypeError("Symbol.prototype.toString requires a Symbol")
	}
	switch this.Sym {
	case runtime.SymIterator:
		return runtime.StrValue("Symbol(Symbol.iterator)"), nil
	case runtime.SymAsyncIterator:
		return runtime.StrValue("Symbol(Symbol.asyncIterator)"), nil
	case runtime.SymToStringTag:
		return runtime.StrValue("Symbol(Symbol.toStringTag)"), nil
	default:
		return runtime.StrValue("Symbol()"), nil
	}
}
