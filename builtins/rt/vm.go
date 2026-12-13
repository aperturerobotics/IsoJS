package rt

import (
	"fmt"
	"math"
	"strconv"
	"sync"
)

// PropFlags describes property descriptor attributes.
type PropFlags uint8

const (
	PropWritable     PropFlags = 1 << 0
	PropEnumerable   PropFlags = 1 << 1
	PropConfigurable PropFlags = 1 << 2
	PropAccessor     PropFlags = 1 << 3

	PropDefault = PropWritable | PropEnumerable | PropConfigurable
	PropHidden  = PropWritable | PropConfigurable
	PropFixed   = 0
)

// ObjFlags tracks object-level integrity and capability flags.
type ObjFlags uint8

const (
	ObjSealed        ObjFlags = 1 << 0
	ObjFrozen        ObjFlags = 1 << 1
	ObjNonExtensible ObjFlags = 1 << 2
	ObjHasAccessors  ObjFlags = 1 << 3
	ObjNamespace     ObjFlags = 1 << 4
)

// Property represents an own property slot on an Object.
type Property struct {
	Key   string
	Value Value
	Get   Value
	Set   Value
	Flags PropFlags
}

// ObjKind discriminates internal object slots on the VM heap.
type ObjKind uint8

const (
	ObjPlain ObjKind = iota
	ObjArray
	ObjArguments
	ObjFunction
	ObjBound
	ObjError
	ObjPromise
	ObjMap
	ObjSet
	ObjWeakMap
	ObjWeakSet
	ObjGenerator
	ObjIterHelper
	ObjArrayIter
	ObjMapIter
	ObjStrIter
	ObjExoticIter
	ObjRegExp
	ObjDate
	ObjBytes
	ObjStorage
	ObjURL
	ObjSearchParams
	ObjHeaders
	ObjBoolean
	ObjNumber
	ObjString
)

// IterKind selects keys, values, or entries for built-in iterators.
type IterKind uint8

const (
	IterKeys IterKind = iota
	IterValues
	IterEntries
)

// NativeFn is the signature of a built-in native function.
type NativeFn func(vm *VM, this Value, args []Value, callee Id) (Value, error)

// JSError represents a thrown JavaScript error value.
type JSError struct {
	Name    string
	Message string
	ObjID   Id
}

// Error implements the Go error interface.
func (e *JSError) Error() string {
	if e.Message == "" {
		return e.Name
	}
	return e.Name + ": " + e.Message
}

// Object is a heap-allocated JavaScript object.
type Object struct {
	ID         Id
	Proto      Id // 0 means null prototype
	Kind       ObjKind
	Flags      ObjFlags
	Props      []Property
	PropIndex  map[string]int
	ArrayItems []Value
	Native     NativeFn
	NativeData Value
	FnName     string
	FnLen      int
	IsAsync    bool
	IsGen      bool
	BoundThis  Value
	BoundFn    Id
	BoundArgs  []Value
	ErrorName  string
	ErrorMsg   string
	MapData    *OrderedMap
	BytesData  *Bytes
	Storage    []byte
	RegExpData any
	IterTarget Id
	IterPos    int
	IterKind   IterKind
	PrimVal    Value
}

// NewObject constructs an initialized Object with a given prototype and kind.
func NewObject(id, proto Id, kind ObjKind) *Object {
	return &Object{
		ID:        id,
		Proto:     proto,
		Kind:      kind,
		PropIndex: make(map[string]int),
	}
}

// GetOwn returns the own property named key, if present.
func (o *Object) GetOwn(key string) (Property, bool) {
	if idx, ok := o.PropIndex[key]; ok {
		return o.Props[idx], true
	}
	return Property{}, false
}

// SetOwn inserts or updates an own data property on o.
func (o *Object) SetOwn(key string, val Value, flags PropFlags) {
	if o.PropIndex == nil {
		o.PropIndex = make(map[string]int)
	}
	if idx, ok := o.PropIndex[key]; ok {
		o.Props[idx].Value = val
		o.Props[idx].Flags = flags
		return
	}
	o.PropIndex[key] = len(o.Props)
	o.Props = append(o.Props, Property{Key: key, Value: val, Flags: flags})
}

// DefineAccessor defines an own getter/setter property on o.
func (o *Object) DefineAccessor(key string, get, set Value, flags PropFlags) {
	if o.PropIndex == nil {
		o.PropIndex = make(map[string]int)
	}
	flags |= PropAccessor
	o.Flags |= ObjHasAccessors
	if idx, ok := o.PropIndex[key]; ok {
		o.Props[idx].Get = get
		o.Props[idx].Set = set
		o.Props[idx].Flags = flags
		return
	}
	o.PropIndex[key] = len(o.Props)
	o.Props = append(o.Props, Property{Key: key, Get: get, Set: set, Flags: flags})
}

// DeleteOwn removes a configurable own property from o.
func (o *Object) DeleteOwn(key string) bool {
	idx, ok := o.PropIndex[key]
	if !ok {
		return true
	}
	if o.Props[idx].Flags&PropConfigurable == 0 {
		return false
	}
	delete(o.PropIndex, key)
	o.Props = append(o.Props[:idx], o.Props[idx+1:]...)
	for i := idx; i < len(o.Props); i++ {
		o.PropIndex[o.Props[i].Key] = i
	}
	return true
}

// HostBuffer is a mutex-guarded byte buffer shared across host boundaries.
type HostBuffer struct {
	mu   sync.Mutex
	Data []byte
}

// Take moves the backing byte slice out of the HostBuffer.
func (h *HostBuffer) Take() []byte {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := h.Data
	h.Data = nil
	return out
}

// HostTypedArray describes a typed-array or ArrayBuffer view passed from host code.
type HostTypedArray struct {
	Kind  Elem
	Buf   *HostBuffer
	Start int
	Len   int
}

// HostLend records an active mapping from a host buffer pointer to a VM storage object.
type HostLend struct {
	Store Id
	Buf   *HostBuffer
}

// Realm holds the well-known built-in prototypes and constructors for a VM instance.
type Realm struct {
	Global              Id
	ObjectProto         Id
	FunctionProto       Id
	ArrayProto          Id
	ErrorProto          Id
	TypeErrorProto      Id
	RangeErrorProto     Id
	SyntaxErrorProto    Id
	ReferenceErrorProto Id
	AggregateErrorProto Id
	URIErrorProto       Id
	BooleanProto        Id
	SymbolProto         Id
	MapProto            Id
	SetProto            Id
	WeakMapProto        Id
	WeakSetProto        Id
	RegExpProto         Id
	IterProto           Id
	ArrayBufferProto    Id
	DataViewProto       Id
	TypedProtos         map[Elem]Id
	MathObj             Id
	JSONObj             Id
	CryptoObj           Id
	TextEncoderProto    Id
	TextDecoderProto    Id
}

// TypedProto returns the prototype Id for the given Elem kind.
func (r *Realm) TypedProto(e Elem) Id {
	if e == ElemArrayBuffer {
		return r.ArrayBufferProto
	}
	if e == ElemDataView {
		return r.DataViewProto
	}
	return r.TypedProtos[e]
}

// VM holds the heap, realm, console log buffer, and host buffer lends.
type VM struct {
	Heap         []*Object // index 0 is unused sentinel so Id(0) means null
	Realm        Realm
	Logs         []string
	ConsoleState any
	Lends        []HostLend
	NextSym      uint32
	NowMS        func() float64
	Strings      []string
	StringIndex  map[string]StrId
}

// NewVM initializes a VM with core prototypes ready for built-in setup.
func NewVM() *VM {
	vm := &VM{
		Heap:        []*Object{nil},
		NextSym:     100,
		StringIndex: make(map[string]StrId),
	}
	vm.Realm.TypedProtos = make(map[Elem]Id)
	vm.Realm.ObjectProto = vm.Alloc(0, ObjPlain)
	vm.Realm.FunctionProto = vm.Alloc(vm.Realm.ObjectProto, ObjFunction)
	vm.Realm.ArrayProto = vm.Alloc(vm.Realm.ObjectProto, ObjPlain)
	vm.Realm.ErrorProto = vm.Alloc(vm.Realm.ObjectProto, ObjPlain)
	vm.Realm.TypeErrorProto = vm.Alloc(vm.Realm.ErrorProto, ObjPlain)
	vm.Realm.RangeErrorProto = vm.Alloc(vm.Realm.ErrorProto, ObjPlain)
	vm.Realm.SyntaxErrorProto = vm.Alloc(vm.Realm.ErrorProto, ObjPlain)
	vm.Realm.ReferenceErrorProto = vm.Alloc(vm.Realm.ErrorProto, ObjPlain)
	vm.Realm.AggregateErrorProto = vm.Alloc(vm.Realm.ErrorProto, ObjPlain)
	vm.Realm.URIErrorProto = vm.Alloc(vm.Realm.ErrorProto, ObjPlain)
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
	id := vm.Alloc(vm.Realm.FunctionProto, ObjFunction)
	o := vm.Heap[id]
	o.Native = fn
	o.NativeData = data
	o.FnName = name
	o.FnLen = length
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
