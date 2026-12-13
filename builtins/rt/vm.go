package rt

import (
	"fmt"
	"math"
	"strconv"
)

// PropFlags describes property descriptor attributes.
type PropFlags uint8

const (
	// PropWritable allows the value to be changed.
	PropWritable PropFlags = 1 << 0
	// PropEnumerable includes the property in enumeration.
	PropEnumerable PropFlags = 1 << 1
	// PropConfigurable allows the property to be deleted or redefined.
	PropConfigurable PropFlags = 1 << 2
	// PropAccessor marks a getter and setter property.
	PropAccessor PropFlags = 1 << 3

	// PropDefault is the default for an ordinary assignment: writable, enumerable
	// and configurable.
	PropDefault = PropWritable | PropEnumerable | PropConfigurable
	// PropHidden is writable and configurable but not enumerable, as built-in
	// methods are.
	PropHidden = PropWritable | PropConfigurable
	// PropFixed is no flags, which makes a property read only, hidden and
	// permanent.
	PropFixed = 0
)

// ObjFlags tracks object-level integrity and capability flags.
type ObjFlags uint8

const (
	// ObjSealed marks a sealed object.
	ObjSealed ObjFlags = 1 << 0
	// ObjFrozen marks a frozen object.
	ObjFrozen ObjFlags = 1 << 1
	// ObjNonExtensible marks an object that cannot be extended.
	ObjNonExtensible ObjFlags = 1 << 2
	// ObjHasAccessors marks an object with at least one accessor property.
	ObjHasAccessors ObjFlags = 1 << 3
	// ObjNamespace marks a module namespace object.
	ObjNamespace ObjFlags = 1 << 4
)

// ObjKind discriminates internal object slots on the VM heap.
type ObjKind uint8

const (
	// ObjPlain is an ordinary object.
	ObjPlain ObjKind = iota
	// ObjArray is an array, whose elements are in ArrayItems.
	ObjArray
	// ObjArguments is an arguments object.
	ObjArguments
	// ObjFunction is a native function.
	ObjFunction
	// ObjBound is a bound function.
	ObjBound
	// ObjError is an error object.
	ObjError
	// ObjPromise is a promise.
	ObjPromise
	// ObjMap is a Map, whose entries are in MapData.
	ObjMap
	// ObjSet is a Set, whose entries are in MapData.
	ObjSet
	// ObjWeakMap is a WeakMap.
	ObjWeakMap
	// ObjWeakSet is a WeakSet.
	ObjWeakSet
	// ObjGenerator is a generator.
	ObjGenerator
	// ObjIterHelper is an iterator helper.
	ObjIterHelper
	// ObjArrayIter is an array iterator.
	ObjArrayIter
	// ObjMapIter is a Map or Set iterator.
	ObjMapIter
	// ObjStrIter is a string iterator.
	ObjStrIter
	// ObjExoticIter is a live iterator over an array or a byte view.
	ObjExoticIter
	// ObjRegExp is a RegExp, whose state is in RegExpData.
	ObjRegExp
	// ObjDate is a Date.
	ObjDate
	// ObjBytes is an ArrayBuffer, DataView, or typed array, which BytesData
	// describes.
	ObjBytes
	// ObjStorage is the raw byte store that the byte views share, which Storage
	// holds.
	ObjStorage
	// ObjURL is a URL.
	ObjURL
	// ObjSearchParams is a URLSearchParams.
	ObjSearchParams
	// ObjHeaders is a Headers.
	ObjHeaders
	// ObjBoolean is a Boolean wrapper object, whose primitive is in PrimVal.
	ObjBoolean
	// ObjNumber is a Number wrapper object.
	ObjNumber
	// ObjString is a String wrapper object.
	ObjString
)

// IterKind selects keys, values, or entries for built-in iterators.
type IterKind uint8

const (
	// IterKeys yields the keys.
	IterKeys IterKind = iota
	// IterValues yields the values.
	IterValues
	// IterEntries yields the key and value pairs.
	IterEntries
)

// NativeFn is the signature of a built-in native function.
type NativeFn func(vm *VM, this Value, args []Value, callee Id) (Value, error)

// VM holds the heap, realm, console log buffer, and host buffer lends.
type VM struct {
	// Heap holds the objects, and slot 0 is an unused sentinel so that Id 0 means
	// null.
	Heap []*Object
	// Realm holds the ids of the well-known prototypes and global objects.
	Realm Realm
	// Logs holds the console output lines.
	Logs []string
	// ConsoleState holds the state of the console built-in.
	ConsoleState any
	// Lends records the host buffers lent to storage objects.
	Lends []HostLend
	// NextSym is the next symbol identifier to allocate, above the well-known
	// symbols.
	NextSym uint32
	// NowMS returns the current time in milliseconds when it is set, for console
	// timers.
	NowMS func() float64
	// Strings holds the interned strings, indexed by StrId.
	Strings []string
	// StringIndex maps an interned string to its StrId.
	StringIndex map[string]StrId
}

// NewVM initializes a VM with core prototypes ready for built-in setup.
func NewVM() *VM {
	// Create the VM with an unused heap slot 0, and the string table.
	vm := &VM{
		Heap:        []*Object{nil},
		NextSym:     100,
		StringIndex: make(map[string]StrId),
	}

	// Create the typed prototype table, and the Object, Function and Array
	// prototypes.
	vm.Realm.TypedProtos = make(map[Elem]Id)
	vm.Realm.ObjectProto = vm.Alloc(0, ObjPlain)
	vm.Realm.FunctionProto = vm.Alloc(vm.Realm.ObjectProto, ObjFunction)
	vm.Realm.ArrayProto = vm.Alloc(vm.Realm.ObjectProto, ObjPlain)

	// Create the Error prototype and the error classes that inherit from it.
	vm.Realm.ErrorProto = vm.Alloc(vm.Realm.ObjectProto, ObjPlain)
	vm.Realm.TypeErrorProto = vm.Alloc(vm.Realm.ErrorProto, ObjPlain)
	vm.Realm.RangeErrorProto = vm.Alloc(vm.Realm.ErrorProto, ObjPlain)
	vm.Realm.SyntaxErrorProto = vm.Alloc(vm.Realm.ErrorProto, ObjPlain)
	vm.Realm.ReferenceErrorProto = vm.Alloc(vm.Realm.ErrorProto, ObjPlain)
	vm.Realm.AggregateErrorProto = vm.Alloc(vm.Realm.ErrorProto, ObjPlain)
	vm.Realm.URIErrorProto = vm.Alloc(vm.Realm.ErrorProto, ObjPlain)

	// Create the primitive wrapper, collection and iterator prototypes, and the
	// global object.
	vm.Realm.BooleanProto = vm.Alloc(vm.Realm.ObjectProto, ObjPlain)
	vm.Realm.SymbolProto = vm.Alloc(vm.Realm.ObjectProto, ObjPlain)
	vm.Realm.MapProto = vm.Alloc(vm.Realm.ObjectProto, ObjPlain)
	vm.Realm.SetProto = vm.Alloc(vm.Realm.ObjectProto, ObjPlain)
	vm.Realm.IterProto = vm.Alloc(vm.Realm.ObjectProto, ObjPlain)
	vm.Realm.Global = vm.Alloc(vm.Realm.ObjectProto, ObjPlain)
	return vm
}

// Alloc allocates a new Object on the heap and returns its Id.
func (vm *VM) Alloc(proto Id, kind ObjKind) Id {
	id := Id(len(vm.Heap))
	vm.Heap = append(vm.Heap, NewObject(id, proto, kind))
	return id
}

// Obj returns the heap Object for id, or nil if out of range.
func (vm *VM) Obj(id Id) *Object {
	if int(id) <= 0 || int(id) >= len(vm.Heap) {
		return nil
	}
	return vm.Heap[id]
}

// InternString interns s and returns its StrId.
func (vm *VM) InternString(s string) StrId {
	// Return the existing id for a known string, otherwise append it to the table.
	if id, ok := vm.StringIndex[s]; ok {
		return id
	}
	id := StrId(len(vm.Strings))
	vm.Strings = append(vm.Strings, s)
	vm.StringIndex[s] = id
	return id
}

// StringText returns the string stored at id.
func (vm *VM) StringText(id StrId) string {
	if int(id) >= len(vm.Strings) {
		return ""
	}
	return vm.Strings[id]
}

// NewPlainObject allocates a plain object inheriting from Object.prototype.
func (vm *VM) NewPlainObject() Id {
	return vm.Alloc(vm.Realm.ObjectProto, ObjPlain)
}

// NewArray allocates an Array object containing items.
func (vm *VM) NewArray(items []Value) Value {
	id := vm.Alloc(vm.Realm.ArrayProto, ObjArray)
	o := vm.Heap[id]
	o.ArrayItems = append([]Value(nil), items...)
	return ObjValue(id)
}

// NewNativeFn allocates a native function object.
func (vm *VM) NewNativeFn(name string, length int, fn NativeFn, data Value) Value {
	// Allocate the function object, and record its native function, data, name and
	// length.
	id := vm.Alloc(vm.Realm.FunctionProto, ObjFunction)
	o := vm.Heap[id]
	o.Native = fn
	o.NativeData = data
	o.FnName = name
	o.FnLen = length

	// Define the name and length properties.
	o.SetOwn("name", StrValue(name), PropConfigurable)
	o.SetOwn("length", NumValue(float64(length)), PropConfigurable)
	return ObjValue(id)
}

// DefineGlobal defines a global property on the realm's global object.
func (vm *VM) DefineGlobal(name string, val Value) {
	vm.Heap[vm.Realm.Global].SetOwn(name, val, PropHidden)
}

// GetGlobal retrieves a property from the realm's global object.
func (vm *VM) GetGlobal(name string) Value {
	if p, ok := vm.Heap[vm.Realm.Global].GetOwn(name); ok {
		return p.Value
	}
	return UndefValue()
}

// DefineCtor creates a constructor function, links its prototype and constructor properties,
// and registers it on the global object.
func (vm *VM) DefineCtor(name string, length int, fn NativeFn, proto Id, data Value) Id {
	// Create the constructor, link it with its prototype, and register it as a
	// global.
	v := vm.NewNativeFn(name, length, fn, data)
	ctorID := v.Obj
	vm.Heap[ctorID].SetOwn("prototype", ObjValue(proto), PropFixed)
	vm.Heap[proto].SetOwn("constructor", v, PropHidden)
	vm.DefineGlobal(name, v)
	return ctorID
}

// DefineMethod installs a non-enumerable native method on target.
func (vm *VM) DefineMethod(target Id, name string, length int, fn NativeFn) {
	m := vm.NewNativeFn(name, length, fn, UndefValue())
	vm.Heap[target].SetOwn(name, m, PropHidden)
}

// DefineConstant installs a non-writable, non-enumerable, non-configurable constant on target.
func (vm *VM) DefineConstant(target Id, name string, val Value) {
	vm.Heap[target].SetOwn(name, val, PropFixed)
}

// GetProp looks up a property along the prototype chain of id.
func (vm *VM) GetProp(id Id, key string) (Value, error) {
	cur := id
	for cur != 0 {
		o := vm.Obj(cur)
		if o == nil {
			break
		}
		if o.Kind == ObjArray {
			if key == "length" {
				return NumValue(float64(len(o.ArrayItems))), nil
			}
			if idx, err := strconv.Atoi(key); err == nil && idx >= 0 && idx < len(o.ArrayItems) {
				return o.ArrayItems[idx], nil
			}
		}
		if p, ok := o.GetOwn(key); ok {
			if p.Flags&PropAccessor != 0 {
				if p.Get.IsObj() {
					return vm.Call(p.Get, ObjValue(id), nil)
				}
				return UndefValue(), nil
			}
			return p.Value, nil
		}
		cur = o.Proto
	}
	return UndefValue(), nil
}

// SetProp sets a property on id, honoring non-extensible/frozen flags and setters.
func (vm *VM) SetProp(id Id, key string, val Value) error {
	// Reject a missing object. For an array index key, update the item in place
	// and grow the array with undefined when the index is past its end. Otherwise
	// call the setter, update a writable property, or add a property to an
	// extensible object.
	o := vm.Obj(id)
	if o == nil {
		return vm.TypeError("Cannot set properties of null or undefined")
	}
	if o.Kind == ObjArray {
		if idx, err := strconv.Atoi(key); err == nil && idx >= 0 {
			if o.Flags&ObjFrozen != 0 {
				return vm.TypeError("Cannot assign to read only property '" + key + "'")
			}
			if idx >= len(o.ArrayItems) {
				if o.Flags&ObjNonExtensible != 0 {
					return vm.TypeError("Cannot add property " + key + ", object is not extensible")
				}
				grown := make([]Value, idx+1)
				copy(grown, o.ArrayItems)
				for i := len(o.ArrayItems); i < idx; i++ {
					grown[i] = UndefValue()
				}
				o.ArrayItems = grown
			}
			o.ArrayItems[idx] = val
			return nil
		}
	}
	if p, ok := o.GetOwn(key); ok {
		if p.Flags&PropAccessor != 0 {
			if p.Set.IsObj() {
				_, err := vm.Call(p.Set, ObjValue(id), []Value{val})
				return err
			}
			return vm.TypeError("Cannot set property " + key + " which has only a getter")
		}
		if p.Flags&PropWritable == 0 || o.Flags&ObjFrozen != 0 {
			return vm.TypeError("Cannot assign to read only property '" + key + "'")
		}
		o.SetOwn(key, val, p.Flags)
		return nil
	}
	if o.Flags&ObjNonExtensible != 0 {
		return vm.TypeError("Cannot add property " + key + ", object is not extensible")
	}
	o.SetOwn(key, val, PropDefault)
	return nil
}

// Call invokes a callable Value (native or bound function) with this and args.
func (vm *VM) Call(callee, this Value, args []Value) (Value, error) {
	if !callee.IsObj() {
		return UndefValue(), vm.TypeError("Value is not a function")
	}
	o := vm.Obj(callee.Obj)
	if o == nil {
		return UndefValue(), vm.TypeError("Value is not a function")
	}
	switch o.Kind {
	case ObjFunction:
		if o.Native == nil {
			return UndefValue(), vm.TypeError("Value is not a function")
		}
		return o.Native(vm, this, args, o.ID)
	case ObjBound:
		combined := make([]Value, 0, len(o.BoundArgs)+len(args))
		combined = append(combined, o.BoundArgs...)
		combined = append(combined, args...)
		return vm.Call(ObjValue(o.BoundFn), o.BoundThis, combined)
	default:
		return UndefValue(), vm.TypeError("Value is not a function")
	}
}

// Construct invokes a constructor function with an uninitialized receiver sentinel.
func (vm *VM) Construct(ctor Value, args []Value) (Value, error) {
	return vm.Call(ctor, UninitValue(), args)
}

// NewError creates a JSError backed by a heap Error object.
func (vm *VM) NewError(name, msg string, proto Id) error {
	// Allocate the error object, set its name and message, and return the Go error
	// that refers to it.
	id := vm.Alloc(proto, ObjError)
	o := vm.Heap[id]
	o.ErrorName = name
	o.ErrorMsg = msg
	o.SetOwn("name", StrValue(name), PropHidden)
	o.SetOwn("message", StrValue(msg), PropHidden)
	return &JSError{Name: name, Message: msg, ObjID: id}
}

// TypeError returns a new TypeError.
func (vm *VM) TypeError(msg string) error {
	return vm.NewError("TypeError", msg, vm.Realm.TypeErrorProto)
}

// RangeError returns a new RangeError.
func (vm *VM) RangeError(msg string) error {
	return vm.NewError("RangeError", msg, vm.Realm.RangeErrorProto)
}

// SyntaxError returns a new SyntaxError.
func (vm *VM) SyntaxError(msg string) error {
	return vm.NewError("SyntaxError", msg, vm.Realm.SyntaxErrorProto)
}

// Arg returns args[i] if in bounds, otherwise undefined.
func Arg(args []Value, i int) Value {
	if i < len(args) {
		return args[i]
	}
	return UndefValue()
}

// NewStorage allocates a backing byte storage object on the heap.
func (vm *VM) NewStorage(data []byte) Id {
	id := vm.Alloc(0, ObjStorage)
	vm.Heap[id].Storage = data
	return id
}

// StorageBytes returns the backing byte slice of a storage object.
func (vm *VM) StorageBytes(store Id) []byte {
	o := vm.Obj(store)
	if o == nil {
		return nil
	}
	return o.Storage
}

// PushLogLine appends a formatted log line to the VM's console output buffer.
func (vm *VM) PushLogLine(line string) {
	vm.Logs = append(vm.Logs, line)
}

// FormatValue returns a concise human-readable representation of v for console output.
func (vm *VM) FormatValue(v Value) string {
	switch v.Kind {
	case KindUndef, KindUninit:
		return "undefined"
	case KindNull:
		return "null"
	case KindBool:
		if v.Bool {
			return "true"
		}
		return "false"
	case KindNum:
		if v.Num == 0 && math.Signbit(v.Num) {
			return "-0"
		}
		return FormatNumber(v.Num)
	case KindStr:
		return v.Str
	case KindBig:
		if v.Big.Value == nil {
			return "0n"
		}
		return v.Big.Value.String() + "n"
	case KindSym:
		return fmt.Sprintf("Symbol(%d)", v.Sym)
	case KindObj:
		o := vm.Obj(v.Obj)
		if o == nil {
			return "[object Object]"
		}
		switch o.Kind {
		case ObjError:
			if o.ErrorMsg == "" {
				return o.ErrorName
			}
			return o.ErrorName + ": " + o.ErrorMsg
		case ObjArray:
			return fmt.Sprintf("[Array(%d)]", len(o.ArrayItems))
		default:
			return "[object Object]"
		}
	default:
		return "undefined"
	}
}
