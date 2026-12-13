// Package web implements URL, URLSearchParams, Headers, crypto, and structuredClone
// builtins for the runtime VM.
package web

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// ObjID identifies an object allocated on the VM heap. Zero denotes no object.
type ObjID uint32

// Atom is an interned property key or symbol identifier.
type Atom uint32

// SymIterator is the well-known Symbol.iterator atom.
const SymIterator Atom = 1

// ValueKind tags the runtime representation of a Value.
type ValueKind uint8

const (
	ValUndef ValueKind = iota
	ValUninit
	ValNull
	ValBool
	ValNum
	ValStr
	ValSym
	ValObj
)

// Value represents a dynamically typed runtime value.
type Value struct {
	Kind ValueKind
	Bool bool
	Num  float64
	Str  string
	Obj  ObjID
}

// Undef returns the undefined value.
func Undef() Value { return Value{Kind: ValUndef} }

// Uninit returns the uninitialized marker used when invoking constructors with new.
func Uninit() Value { return Value{Kind: ValUninit} }

// Null returns the null value.
func Null() Value { return Value{Kind: ValNull} }

// BoolVal returns a boolean Value.
func BoolVal(b bool) Value { return Value{Kind: ValBool, Bool: b} }

// NumVal returns a numeric Value.
func NumVal(n float64) Value { return Value{Kind: ValNum, Num: n} }

// StrVal returns a string Value.
func StrVal(s string) Value { return Value{Kind: ValStr, Str: s} }

// SymVal returns a symbol Value.
func SymVal(desc string) Value { return Value{Kind: ValSym, Str: desc} }

// ObjVal returns an object reference Value.
func ObjVal(id ObjID) Value { return Value{Kind: ValObj, Obj: id} }

// IsNullish reports whether v is undefined or null.
func (v Value) IsNullish() bool {
	return v.Kind == ValUndef || v.Kind == ValNull
}

// IsTruthy reports the boolean coercion of v.
func (v Value) IsTruthy() bool {
	switch v.Kind {
	case ValUndef, ValUninit, ValNull:
		return false
	case ValBool:
		return v.Bool
	case ValNum:
		return v.Num != 0 && !math.IsNaN(v.Num)
	case ValStr:
		return len(v.Str) > 0
	default:
		return true
	}
}

// AsObj returns the object ID if v is an object value.
func (v Value) AsObj() (ObjID, bool) {
	if v.Kind == ValObj {
		return v.Obj, true
	}
	return 0, false
}

// Pair is a name-value string entry used by URLSearchParams and Headers.
type Pair struct {
	Name  string
	Value string
}

// IterKind selects what an iterator yields at each step.
type IterKind uint8

const (
	IterKeys IterKind = iota
	IterValues
	IterEntries
)

// ElemKind identifies the element type of a typed array, ArrayBuffer, or DataView.
type ElemKind uint8

const (
	ElemI8 ElemKind = iota
	ElemU8
	ElemU8Clamped
	ElemI16
	ElemU16
	ElemI32
	ElemU32
	ElemF16
	ElemF32
	ElemF64
	ElemBigI64
	ElemBigU64
	ElemArrayBuffer
	ElemDataView
)

// IsFloat reports whether the element kind is a floating-point typed array.
func (e ElemKind) IsFloat() bool {
	return e == ElemF16 || e == ElemF32 || e == ElemF64
}

// IsTypedArray reports whether the element kind is a typed array (not ArrayBuffer or DataView).
func (e ElemKind) IsTypedArray() bool {
	return e != ElemArrayBuffer && e != ElemDataView
}

// BytesData holds backing storage and view window for ArrayBuffer, DataView, and typed arrays.
type BytesData struct {
	Store  []byte
	Offset int
	Length int
	Elem   ElemKind
	Buffer ObjID // backing ArrayBuffer object ID, if any
}

// Slice returns the active byte slice of the view.
func (b *BytesData) Slice() []byte {
	return b.Store[b.Offset : b.Offset+b.Length]
}

// RegExpData holds a compiled regular expression's pattern, flags, and lastIndex.
type RegExpData struct {
	Source    string
	Flags     string
	LastIndex int
}

// MapEntry stores a single key-value entry in a Map or Set.
type MapEntry struct {
	Key   Value
	Value Value
}

// MapData stores ordered entries for Map and Set objects.
type MapData struct {
	Entries []MapEntry
}

// Set inserts or updates a key-value entry using SameValueZero equality.
func (m *MapData) Set(key, val Value) {
	for i := range m.Entries {
		if sameValueZero(m.Entries[i].Key, key) {
			m.Entries[i].Value = val
			return
		}
	}
	m.Entries = append(m.Entries, MapEntry{Key: key, Value: val})
}

func sameValueZero(a, b Value) bool {
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case ValUndef, ValUninit, ValNull:
		return true
	case ValBool:
		return a.Bool == b.Bool
	case ValNum:
		if math.IsNaN(a.Num) && math.IsNaN(b.Num) {
			return true
		}
		return a.Num == b.Num
	case ValStr, ValSym:
		return a.Str == b.Str
	case ValObj:
		return a.Obj == b.Obj
	default:
		return false
	}
}

// IterData tracks state for a live iterator over URLSearchParams or Headers.
type IterData struct {
	Target ObjID
	Pos    int
	Kind   IterKind
}

// ObjKind discriminates the internal slot type of a heap object.
type ObjKind uint8

const (
	KindOrdinary ObjKind = iota
	KindArray
	KindFunc
	KindUrl
	KindSearchParams
	KindHeaders
	KindIterator
	KindMap
	KindSet
	KindDate
	KindRegExp
	KindBytes
	KindError
	KindArguments
	KindTextDecoder
)

// NativeFunc is the signature of a native builtin function.
type NativeFunc func(vm *VM, this Value, args []Value, callee ObjID) (Value, error)

// Property stores a single own property on a heap object.
type Property struct {
	Key        Atom
	Val        Value
	Enumerable bool
	Getter     NativeFunc
	Setter     NativeFunc
}

// Obj represents a heap-allocated object with prototype, kind, own properties, and internal data.
type Obj struct {
	Proto     ObjID
	Kind      ObjKind
	Props     []Property
	Sparse    bool
	SparseLen int

	// Typed internal slots.
	Fn      NativeFunc
	FnName  string
	FnData  Value
	Items   []Value
	Url     *UrlData
	Params  *Params
	Headers *HeaderList
	Iter    *IterData
	Map     *MapData
	Date    float64
	RegExp  *RegExpData
	Bytes   *BytesData
}

// JSError represents a thrown JavaScript error with name and message.
type JSError struct {
	Name    string
	Message string
}

func (e *JSError) Error() string {
	if e.Message == "" {
		return e.Name
	}
	return e.Name + ": " + e.Message
}

// StdProtos holds standard realm prototypes and global objects.
type StdProtos struct {
	ObjectProto         ObjID
	ArrayProto          ObjID
	UrlProto            ObjID
	ParamsProto         ObjID
	HeadersProto        ObjID
	IteratorProto       ObjID
	CryptoObj           ObjID
	MapProto            ObjID
	SetProto            ObjID
	DateProto           ObjID
	RegExpProto         ObjID
	ArrayBufferProto    ObjID
	DataViewProto       ObjID
	TypedArrayProto     ObjID
	ErrorProto          ObjID
	TypeErrorProto      ObjID
	RangeErrorProto     ObjID
	SyntaxErrorProto    ObjID
	ReferenceErrorProto ObjID
	URIErrorProto       ObjID
	AggregateErrorProto ObjID
}

// VM is the execution environment hosting objects, interned atoms, globals, and host hooks.
type VM struct {
	Heap           []*Obj
	Globals        map[Atom]Value
	Std            StdProtos
	WebSetupDone   bool
	RandomProvider func(buf []byte) error
	RNG            uint64
	MaxCloneDepth  int

	atomToStr []string
	strToAtom map[string]Atom
}

// DefaultMaxCloneDepth is the recursion limit for structuredClone when MaxCloneDepth is zero.
const DefaultMaxCloneDepth = 128

// defaultRNGSeed is the non-zero initial state for the xorshift64 fallback generator.
const defaultRNGSeed uint64 = 0x9e3779b97f4a7c15

// NewVM initializes a fresh VM with core prototypes and well-known atoms.
func NewVM() *VM {
	vm := &VM{
		Heap:          []*Obj{nil}, // index 0 is reserved
		Globals:       make(map[Atom]Value),
		RNG:           defaultRNGSeed,
		MaxCloneDepth: DefaultMaxCloneDepth,
		atomToStr:     []string{"", "Symbol.iterator"},
		strToAtom:     map[string]Atom{"Symbol.iterator": SymIterator},
	}

	// Allocate core object, collection, and binary prototypes.
	vm.Std.ObjectProto = vm.Alloc(&Obj{Kind: KindOrdinary})
	vm.Std.ArrayProto = vm.Alloc(&Obj{Proto: vm.Std.ObjectProto, Kind: KindOrdinary})
	vm.Std.IteratorProto = vm.Alloc(&Obj{Proto: vm.Std.ObjectProto, Kind: KindOrdinary})
	vm.Std.MapProto = vm.Alloc(&Obj{Proto: vm.Std.ObjectProto, Kind: KindOrdinary})
	vm.Std.SetProto = vm.Alloc(&Obj{Proto: vm.Std.ObjectProto, Kind: KindOrdinary})
	vm.Std.DateProto = vm.Alloc(&Obj{Proto: vm.Std.ObjectProto, Kind: KindOrdinary})
	vm.Std.RegExpProto = vm.Alloc(&Obj{Proto: vm.Std.ObjectProto, Kind: KindOrdinary})

	// Allocate binary buffer/view and standard error prototypes.
	vm.Std.ArrayBufferProto = vm.Alloc(&Obj{Proto: vm.Std.ObjectProto, Kind: KindOrdinary})
	vm.Std.DataViewProto = vm.Alloc(&Obj{Proto: vm.Std.ObjectProto, Kind: KindOrdinary})
	vm.Std.TypedArrayProto = vm.Alloc(&Obj{Proto: vm.Std.ObjectProto, Kind: KindOrdinary})
	vm.Std.ErrorProto = vm.Alloc(&Obj{Proto: vm.Std.ObjectProto, Kind: KindOrdinary})
	vm.Std.TypeErrorProto = vm.Alloc(&Obj{Proto: vm.Std.ErrorProto, Kind: KindOrdinary})
	vm.Std.RangeErrorProto = vm.Alloc(&Obj{Proto: vm.Std.ErrorProto, Kind: KindOrdinary})
	vm.Std.SyntaxErrorProto = vm.Alloc(&Obj{Proto: vm.Std.ErrorProto, Kind: KindOrdinary})
	vm.Std.ReferenceErrorProto = vm.Alloc(&Obj{Proto: vm.Std.ErrorProto, Kind: KindOrdinary})
	vm.Std.URIErrorProto = vm.Alloc(&Obj{Proto: vm.Std.ErrorProto, Kind: KindOrdinary})
	vm.Std.AggregateErrorProto = vm.Alloc(&Obj{Proto: vm.Std.ErrorProto, Kind: KindOrdinary})

	// Install Symbol.iterator returning self on IteratorProto.
	selfIter := vm.NativeFn("[Symbol.iterator]", func(_ *VM, this Value, _ []Value, _ ObjID) (Value, error) {
		return this, nil
	}, Undef())
	vm.DefineHidden(vm.Std.IteratorProto, SymIterator, selfIter)
	return vm
}

// Intern returns the Atom for s, creating one if it does not yet exist.
func (vm *VM) Intern(s string) Atom {
	if a, ok := vm.strToAtom[s]; ok {
		return a
	}
	a := Atom(len(vm.atomToStr))
	vm.atomToStr = append(vm.atomToStr, s)
	vm.strToAtom[s] = a
	return a
}

// AtomText returns the string associated with atom a.
func (vm *VM) AtomText(a Atom) string {
	if int(a) < len(vm.atomToStr) {
		return vm.atomToStr[a]
	}
	return ""
}

// Alloc adds an object to the VM heap and returns its ObjID.
func (vm *VM) Alloc(o *Obj) ObjID {
	id := ObjID(len(vm.Heap))
	vm.Heap = append(vm.Heap, o)
	return id
}

// Obj returns the heap object for id, or nil if out of range.
func (vm *VM) Obj(id ObjID) *Obj {
	if id == 0 || int(id) >= len(vm.Heap) {
		return nil
	}
	return vm.Heap[id]
}

// Plain allocates a plain ordinary object with the given prototype.
func (vm *VM) Plain(proto ObjID) ObjID {
	return vm.Alloc(&Obj{Proto: proto, Kind: KindOrdinary})
}

// NewObject allocates a plain object inheriting from Object.prototype.
func (vm *VM) NewObject() ObjID {
	return vm.Plain(vm.Std.ObjectProto)
}

// NewArray allocates an Array object containing items.
func (vm *VM) NewArray(items []Value) Value {
	if items == nil {
		items = []Value{}
	}
	return ObjVal(vm.Alloc(&Obj{
		Proto: vm.Std.ArrayProto,
		Kind:  KindArray,
		Items: items,
	}))
}

// NativeFn allocates a native function object.
func (vm *VM) NativeFn(name string, fn NativeFunc, data Value) Value {
	return ObjVal(vm.Alloc(&Obj{
		Proto:  vm.Std.ObjectProto,
		Kind:   KindFunc,
		Fn:     fn,
		FnName: name,
		FnData: data,
	}))
}

// DefineCtor creates a constructor function, links its prototype, and registers it globally.
func (vm *VM) DefineCtor(name string, fn NativeFunc, proto ObjID, data Value) ObjID {
	ctorVal := vm.NativeFn(name, fn, data)
	ctorID := ctorVal.Obj
	vm.DefineHidden(ctorID, vm.Intern("prototype"), ObjVal(proto))
	vm.DefineHidden(proto, vm.Intern("constructor"), ctorVal)
	vm.Global(name, ctorVal)
	return ctorID
}

// Methods installs a table of non-enumerable native methods on objID.
func (vm *VM) Methods(objID ObjID, methods []struct {
	Name string
	Fn   NativeFunc
}) {
	for _, m := range methods {
		fn := vm.NativeFn(m.Name, m.Fn, Undef())
		vm.DefineHidden(objID, vm.Intern(m.Name), fn)
	}
}

// Global sets a global binding by name.
func (vm *VM) Global(name string, val Value) {
	vm.Globals[vm.Intern(name)] = val
}

// GetGlobal returns a global binding by name.
func (vm *VM) GetGlobal(name string) Value {
	if v, ok := vm.Globals[vm.Intern(name)]; ok {
		return v
	}
	return Undef()
}

// Define sets an own enumerable data property on objID.
func (vm *VM) Define(objID ObjID, key Atom, val Value) {
	vm.setOwnProp(objID, Property{Key: key, Val: val, Enumerable: true})
}

// DefineHidden sets an own non-enumerable data property on objID.
func (vm *VM) DefineHidden(objID ObjID, key Atom, val Value) {
	vm.setOwnProp(objID, Property{Key: key, Val: val, Enumerable: false})
}

// DefineAccessor sets an own non-enumerable accessor property on objID.
func (vm *VM) DefineAccessor(objID ObjID, key Atom, get, set NativeFunc) {
	vm.setOwnProp(objID, Property{Key: key, Getter: get, Setter: set, Enumerable: false})
}

func (vm *VM) setOwnProp(objID ObjID, prop Property) {
	o := vm.Obj(objID)
	if o == nil {
		return
	}
	if o.Kind == KindArray {
		if idx, ok := parseArrayIndex(vm.AtomText(prop.Key)); ok {
			for len(o.Items) <= idx {
				o.Items = append(o.Items, Uninit())
			}
			o.Items[idx] = prop.Val
			return
		}
	}
	for i := range o.Props {
		if o.Props[i].Key == prop.Key {
			o.Props[i] = prop
			return
		}
	}
	o.Props = append(o.Props, prop)
}

// hasPropGetter reports whether objID or its prototype chain defines a getter for key.
func (vm *VM) hasPropGetter(objID ObjID, key Atom) bool {
	for cur := objID; cur != 0; {
		o := vm.Obj(cur)
		if o == nil {
			break
		}
		for i := range o.Props {
			if o.Props[i].Key == key {
				return o.Props[i].Getter != nil
			}
		}
		cur = o.Proto
	}
	return false
}

// HasOwnProp reports whether objID has an own property with key.
func (vm *VM) HasOwnProp(objID ObjID, key Atom) bool {
	o := vm.Obj(objID)
	if o == nil {
		return false
	}
	for i := range o.Props {
		if o.Props[i].Key == key {
			return true
		}
	}
	return false
}

// GetObj reads a property from objID or its prototype chain without invoking getters.
func (vm *VM) GetObj(objID ObjID, key Atom) Value {
	for cur := objID; cur != 0; {
		o := vm.Obj(cur)
		if o == nil {
			break
		}
		if o.Kind == KindUrl {
			if v, ok := UrlGet(vm, cur, key); ok {
				return v
			}
		}
		if o.Kind == KindSearchParams && vm.AtomText(key) == "size" {
			return NumVal(float64(ParamsSize(vm, cur)))
		}
		for i := range o.Props {
			if o.Props[i].Key == key {
				return o.Props[i].Val
			}
		}
		cur = o.Proto
	}
	return Undef()
}

// GetProp reads a property from objID, invoking accessors and URL/Params getters.
func (vm *VM) GetProp(objID ObjID, key Atom) (Value, error) {
	o := vm.Obj(objID)
	if o == nil {
		return Undef(), nil
	}
	if o.Kind == KindUrl {
		if v, ok := UrlGet(vm, objID, key); ok {
			return v, nil
		}
	}
	if o.Kind == KindSearchParams && vm.AtomText(key) == "size" {
		return NumVal(float64(ParamsSize(vm, objID))), nil
	}
	if o.Kind == KindArray {
		name := vm.AtomText(key)
		if name == "length" {
			if o.Sparse {
				return NumVal(float64(o.SparseLen)), nil
			}
			return NumVal(float64(len(o.Items))), nil
		}
		if idx, ok := parseArrayIndex(name); ok && idx < len(o.Items) {
			if o.Items[idx].Kind != ValUninit {
				return o.Items[idx], nil
			}
		}
	}
	for cur := objID; cur != 0; {
		co := vm.Obj(cur)
		if co == nil {
			break
		}
		for i := range co.Props {
			if co.Props[i].Key == key {
				if co.Props[i].Getter != nil {
					return co.Props[i].Getter(vm, ObjVal(objID), nil, 0)
				}
				return co.Props[i].Val, nil
			}
		}
		cur = co.Proto
	}
	return Undef(), nil
}

// SetProp writes a property on objID, dispatching URL setters and accessors.
func (vm *VM) SetProp(objID ObjID, key Atom, val Value) error {
	o := vm.Obj(objID)
	if o == nil {
		return nil
	}
	if o.Kind == KindUrl {
		if err, handled := UrlSet(vm, objID, key, val); handled {
			return err
		}
	}
	for cur := objID; cur != 0; {
		co := vm.Obj(cur)
		if co == nil {
			break
		}
		for i := range co.Props {
			if co.Props[i].Key == key {
				if co.Props[i].Setter != nil {
					_, err := co.Props[i].Setter(vm, ObjVal(objID), []Value{val}, 0)
					return err
				}
				if co.Props[i].Getter != nil {
					return vm.OnlyGetter(objID, key)
				}
				break
			}
		}
		cur = co.Proto
	}
	vm.Define(objID, key, val)
	return nil
}

// OwnEntries returns the own enumerable (key, value) pairs of objID in insertion order.
func (vm *VM) OwnEntries(objID ObjID) []struct {
	Key Atom
	Val Value
} {
	o := vm.Obj(objID)
	if o == nil {
		return nil
	}
	var out []struct {
		Key Atom
		Val Value
	}
	if o.Kind == KindArray {
		for i, item := range o.Items {
			if item.Kind == ValUninit {
				continue
			}
			out = append(out, struct {
				Key Atom
				Val Value
			}{Key: vm.Intern(strconv.Itoa(i)), Val: item})
		}
	}
	for _, p := range o.Props {
		if !p.Enumerable {
			continue
		}
		out = append(out, struct {
			Key Atom
			Val Value
		}{Key: p.Key, Val: p.Val})
	}
	return out
}

// Call invokes fnVal with this and args.
func (vm *VM) Call(fnVal Value, this Value, args ...Value) (Value, error) {
	id, ok := fnVal.AsObj()
	if !ok {
		return Undef(), vm.TypeError("Value is not callable.")
	}
	o := vm.Obj(id)
	if o == nil || o.Kind != KindFunc || o.Fn == nil {
		return Undef(), vm.TypeError("Value is not callable.")
	}
	return o.Fn(vm, this, args, id)
}

// Construct invokes a constructor function with new semantics (this = Uninit).
func (vm *VM) Construct(ctorVal Value, args ...Value) (Value, error) {
	return vm.Call(ctorVal, Uninit(), args...)
}

// CallMethod looks up method name on target and invokes it with target as this.
func (vm *VM) CallMethod(target Value, method string, args ...Value) (Value, error) {
	id, ok := target.AsObj()
	if !ok {
		return Undef(), vm.TypeError(fmt.Sprintf("Cannot read properties of %s", vm.DescribeValue(target)))
	}
	fn, err := vm.GetProp(id, vm.Intern(method))
	if err != nil {
		return Undef(), err
	}
	return vm.Call(fn, target, args...)
}

// TypeError constructs a JSError with Name "TypeError".
func (vm *VM) TypeError(msg string) error {
	return &JSError{Name: "TypeError", Message: msg}
}

// RangeError constructs a JSError with Name "RangeError".
func (vm *VM) RangeError(msg string) error {
	return &JSError{Name: "RangeError", Message: msg}
}

// Error constructs a generic JSError with Name "Error".
func (vm *VM) Error(msg string) error {
	return &JSError{Name: "Error", Message: msg}
}

// OnlyGetter returns the TypeError for writing to a getter-only property.
func (vm *VM) OnlyGetter(id ObjID, key Atom) error {
	return vm.TypeError(fmt.Sprintf("Cannot set property %s which has only a getter", vm.AtomText(key)))
}

// StringOf coerces v to a string, rejecting Symbols with a TypeError.
func (vm *VM) StringOf(v Value) (string, error) {
	switch v.Kind {
	case ValUndef, ValUninit:
		return "undefined", nil
	case ValNull:
		return "null", nil
	case ValBool:
		if v.Bool {
			return "true", nil
		}
		return "false", nil
	case ValNum:
		return formatNumber(v.Num), nil
	case ValStr:
		return v.Str, nil
	case ValSym:
		return "", vm.TypeError("Cannot convert a Symbol value to a string")
	case ValObj:
		o := vm.Obj(v.Obj)
		if o != nil {
			if o.Kind == KindUrl {
				return UrlHref(vm, v.Obj), nil
			}
			if o.Kind == KindSearchParams {
				return ParamsText(vm, v.Obj), nil
			}
			// Check for a custom toString method on the object.
			fn := vm.GetObj(v.Obj, vm.Intern("toString"))
			if fnID, ok := fn.AsObj(); ok {
				if fo := vm.Obj(fnID); fo != nil && fo.Kind == KindFunc && fo.Fn != nil {
					res, err := fo.Fn(vm, v, nil, fnID)
					if err != nil {
						return "", err
					}
					if res.Kind != ValObj {
						return vm.StringOf(res)
					}
				}
			}
		}
		return "[object Object]", nil
	default:
		return "", nil
	}
}

// DescribeValue returns a human-readable description of v for error messages.
func (vm *VM) DescribeValue(v Value) string {
	switch v.Kind {
	case ValUndef, ValUninit:
		return "undefined"
	case ValNull:
		return "null"
	case ValBool:
		if v.Bool {
			return "true"
		}
		return "false"
	case ValNum:
		return formatNumber(v.Num)
	case ValStr:
		return strconv.Quote(v.Str)
	case ValSym:
		return "Symbol(" + v.Str + ")"
	case ValObj:
		o := vm.Obj(v.Obj)
		if o == nil {
			return "object"
		}
		switch o.Kind {
		case KindFunc:
			return "function"
		case KindArray:
			return "Array"
		case KindUrl:
			return "URL"
		case KindSearchParams:
			return "URLSearchParams"
		case KindHeaders:
			return "Headers"
		case KindMap:
			return "Map"
		case KindSet:
			return "Set"
		case KindDate:
			return "Date"
		case KindRegExp:
			return "RegExp"
		case KindBytes:
			if o.Bytes == nil {
				return "Object"
			}
			return elemName(o.Bytes.Elem)
		case KindError:
			return "Error"
		default:
			return "Object"
		}
	default:
		return "unknown"
	}
}

func elemName(e ElemKind) string {
	switch e {
	case ElemI8:
		return "Int8Array"
	case ElemU8:
		return "Uint8Array"
	case ElemU8Clamped:
		return "Uint8ClampedArray"
	case ElemI16:
		return "Int16Array"
	case ElemU16:
		return "Uint16Array"
	case ElemI32:
		return "Int32Array"
	case ElemU32:
		return "Uint32Array"
	case ElemF16:
		return "Float16Array"
	case ElemF32:
		return "Float32Array"
	case ElemF64:
		return "Float64Array"
	case ElemBigI64:
		return "BigInt64Array"
	case ElemBigU64:
		return "BigUint64Array"
	case ElemArrayBuffer:
		return "ArrayBuffer"
	case ElemDataView:
		return "DataView"
	default:
		return "TypedArray"
	}
}

// formatNumber renders n as JavaScript's Number.prototype.toString does.
func formatNumber(n float64) string {
	switch {
	case math.IsNaN(n):
		return "NaN"
	case math.IsInf(n, 1):
		return "Infinity"
	case math.IsInf(n, -1):
		return "-Infinity"
	case n == 0:
		return "0"
	case n < 0:
		return "-" + formatNumber(-n)
	}

	// Shortest round-trip digits and decimal exponent, e.g. 1.2345e+06 -> "12345", point at 7.
	mant, expText, _ := strings.Cut(strconv.FormatFloat(n, 'e', -1, 64), "e")
	digits := strings.Replace(mant, ".", "", 1)
	exp, _ := strconv.Atoi(expText)
	k, point := len(digits), exp+1

	switch {
	case k <= point && point <= 21:
		return digits + strings.Repeat("0", point-k)
	case 0 < point && point <= 21:
		return digits[:point] + "." + digits[point:]
	case -6 < point && point <= 0:
		return "0." + strings.Repeat("0", -point) + digits
	}
	out := digits[:1]
	if k > 1 {
		out += "." + digits[1:]
	}
	sign := "+"
	if point-1 < 0 {
		sign = "-"
	}
	return out + "e" + sign + strconv.Itoa(abs(point-1))
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func parseArrayIndex(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, strconv.Itoa(n) == s
}

// sanitizeUSV converts s to a USVString: each lone surrogate (a three-byte WTF-8 sequence)
// and each maximal invalid UTF-8 subpart becomes U+FFFD, while a WTF-8 surrogate pair is
// joined into its supplementary code point.
func sanitizeUSV(s string) string {
	return toValidUTF8(s, true)
}

// toValidUTF8 replaces each maximal invalid UTF-8 subpart of s with U+FFFD, as Rust's
// String::from_utf8_lossy does. With wtf8, encoded surrogates are handled as in sanitizeUSV.
func toValidUTF8(s string, wtf8 bool) string {
	if utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r != utf8.RuneError || size > 1 {
			b.WriteString(s[i : i+size])
			i += size
			continue
		}
		if hi, ok := surrogateAt(s, i); ok && wtf8 {
			if lo, ok := surrogateAt(s, i+3); ok && utf16.IsSurrogate(hi) && hi < 0xDC00 && lo >= 0xDC00 {
				b.WriteRune(utf16.DecodeRune(hi, lo))
				i += 6
				continue
			}
			b.WriteRune(utf8.RuneError)
			i += 3
			continue
		}
		b.WriteRune(utf8.RuneError)
		i += invalidSubpartLen(s[i:])
	}
	return b.String()
}

// surrogateAt decodes a WTF-8 encoded surrogate code point (ED A0..BF 80..BF) at s[i:].
func surrogateAt(s string, i int) (rune, bool) {
	if i+2 >= len(s) || s[i] != 0xED || s[i+1] < 0xA0 || s[i+1] > 0xBF || s[i+2] < 0x80 || s[i+2] > 0xBF {
		return 0, false
	}
	return 0xD000 | rune(s[i+1]&0x3F)<<6 | rune(s[i+2]&0x3F), true
}

// invalidSubpartLen returns the length of the maximal subpart of an invalid UTF-8 sequence at
// the start of s: its lead byte plus any continuation bytes that could still begin a valid sequence.
func invalidSubpartLen(s string) int {
	lo, hi := byte(0x80), byte(0xBF)
	need := 0
	switch c := s[0]; {
	case c >= 0xC2 && c <= 0xDF:
		need = 1
	case c == 0xE0:
		need, lo = 2, 0xA0
	case c == 0xED:
		need, hi = 2, 0x9F
	case c >= 0xE1 && c <= 0xEF:
		need = 2
	case c == 0xF0:
		need, lo = 3, 0x90
	case c >= 0xF1 && c <= 0xF3:
		need = 3
	case c == 0xF4:
		need, hi = 3, 0x8F
	default:
		return 1
	}
	n := 1
	for n <= need && n < len(s) && s[n] >= lo && s[n] <= hi {
		n++
		lo, hi = 0x80, 0xBF
	}
	return n
}
