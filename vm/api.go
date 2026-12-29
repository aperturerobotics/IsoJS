package vm

// This file is the host-facing helper API used by the built-in packages
// (builtins/bytes, builtins/collections, builtins/uri) and by conversion.
// Host functions are ordinary Go functions returning (Value, error); they are
// adapted to the VM's Res-based NativeFn calling convention here, and thrown
// JavaScript values travel through Go code as *RuntimeError.

import (
	"fmt"
	"math"
)

// VM is the host-facing name of the virtual machine.
type VM = Vm

// ID is the host-facing name of a heap object identifier.
type ID = Id

// KindBigInt is the host-facing name of the BigInt value kind.
const KindBigInt = KindBig

// NumByteKinds is the number of byte view kinds: twelve typed arrays plus
// ArrayBuffer and DataView. Realm.BytesProtos is indexed by their element code.
const NumByteKinds = 14

// Undef returns the undefined value.
func Undef() Value { return UndefValue() }

// Arg returns args[i], or undefined when fewer arguments were passed.
func Arg(args []Value, i int) Value {
	if i >= 0 && i < len(args) {
		return args[i]
	}
	return UndefValue()
}

// IsPrimitive reports whether v is not an object.
func (v Value) IsPrimitive() bool { return v.Kind != KindObj }

// FormatNumber formats x as ECMAScript Number::toString does.
func FormatNumber(x float64) string { return formatJSNumber(x) }

// AppendNumber appends x's Number::toString(10) text to dst, as FormatNumber
// formats it, without allocating beyond dst's growth.
func AppendNumber(dst []byte, x float64) []byte { return appendJSNumber(dst, x) }

// SameValue implements ECMAScript SameValue for values that need no string
// table: numbers, booleans, objects, symbols, and BigInts. Strings are equal
// only when they share a buffer; use (*Vm).SameValue to compare string text.
func SameValue(a, b Value) bool {
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case KindNum:
		x, y := a.Num, b.Num
		return (math.IsNaN(x) && math.IsNaN(y)) || (x == y && math.Signbit(x) == math.Signbit(y))
	case KindBig:
		// Equal inline values share one encoding and equal values the VM
		// interned share one object. builtins/bigint interns apart from the
		// VM, so (*Vm).SameValue compares values.
		return sameBigRep(a, b)
	case KindStr:
		return a.Str() == b.Str()
	case KindObj:
		return a.Obj() == b.Obj()
	case KindBool:
		return a.Bool == b.Bool
	case KindSym:
		return a.Sym() == b.Sym()
	default:
		return true
	}
}

// NewDefault creates a VM with no host integration, no limits, and a fresh
// string table, which is what tests and standalone tools need.
func NewDefault() *Vm {
	return New(RunHost{}, Limits{}, NewStrings())
}

// ---------- host object payloads ----------

// ObjFlags holds host-level flags on an object.
type ObjFlags uint16

const (
	// FlagOpaque marks host objects whose conversion to a primitive must not
	// call program methods; they convert as "[object Object]".
	FlagOpaque ObjFlags = 1 << iota
	// FlagNotCallback marks built-ins that may not be passed as callbacks.
	FlagNotCallback
	// FlagConstructor marks host constructors, which receive an uninitialized
	// receiver when called with new and allocate their own instance.
	FlagConstructor
	// FlagNonExtensible marks objects that may not gain new elements or properties.
	FlagNonExtensible
	// FlagSealed marks objects whose elements and properties may not be added or removed.
	FlagSealed
	// FlagFrozen marks objects whose elements and properties may not change at all.
	FlagFrozen
	// FlagNameDeleted marks a closure whose virtual name was deleted.
	FlagNameDeleted
	// FlagLengthDeleted marks a closure whose virtual length was deleted.
	FlagLengthDeleted
	// FlagSparse marks an array that keeps elements past its Items as own
	// index properties and its length as a hidden property (see sparse.go).
	FlagSparse
	// FlagCompanion marks a built-in accessor's native getter or setter
	// that OwnSlot has handed out, as psychoscript's own_slot turns the
	// prototype's slot into companions (see AccessorIncompatible).
	FlagCompanion
	// FlagRestricted marks a half of Function.prototype's caller or
	// arguments accessor, which psychoscript's super write sends through
	// companion_set rather than calling (see putSuper).
	FlagRestricted
	// FlagForInRecord marks the private array a for-in loop steps its keys
	// through, which no program value can reach (see Vm.forInSpare).
	FlagForInRecord
	// FlagProtector marks a prototype holding one of the array-iteration
	// protector's slots while the protector is exact (walkExact): an inline
	// cache write skips such an object, so each write of it reaches guard.
	FlagProtector
)

// Hint is the preferred type for ToPrimitive.
type Hint uint8

const (
	// HintDefault is the hint for operations that do not prefer a type.
	HintDefault Hint = iota
	// HintNumber is the hint that prefers a number.
	HintNumber
	// HintString is the hint that prefers a string.
	HintString
)

// MapIterData is the cursor of a Map or Set iterator.
type MapIterData struct {
	// Target is the Map or Set being iterated.
	Target Id
	// Pos is the position in Target's table to step from, or mapIterDone.
	Pos int
	// Kind selects keys, values, or entries.
	Kind IterKind
}

// CombKind selects a promise combinator.
type CombKind uint8

const (
	// CombAll is Promise.all.
	CombAll CombKind = iota
	// CombAllSettled is Promise.allSettled.
	CombAllSettled
	// CombAny is Promise.any.
	CombAny
	// CombRace is Promise.race.
	CombRace
)

// ---------- errors ----------

// Throw wraps the thrown value val as a Go error.
func (v *Vm) Throw(val Value) error {
	return &RuntimeError{Val: val, Msg: v.describeThrown(val)}
}

// describeThrown renders a thrown value as "Name: message" for errors, or as
// its string conversion otherwise.
func (v *Vm) describeThrown(val Value) string {
	if val.Kind == KindObj {
		name, _ := v.primitiveText(v.getObjProp(val.Obj(), v.Names.Name))
		msg, _ := v.primitiveText(v.getObjProp(val.Obj(), v.Names.Message))
		switch {
		case name == "undefined" || name == "":
			return msg
		case msg == "" || msg == "undefined":
			return name
		default:
			return name + ": " + msg
		}
	}
	s, _ := v.primitiveText(val)
	return s
}

// ThrowTypeError returns a thrown TypeError with message msg.
func (v *Vm) ThrowTypeError(msg string) error { return v.Throw(v.TypeError(msg)) }

// ThrowRangeError returns a thrown RangeError with message msg.
func (v *Vm) ThrowRangeError(msg string) error { return v.Throw(v.RangeError(msg)) }

// URIError creates a URIError object with message msg.
func (v *Vm) URIError(msg string) Value { return v.MakeError(v.Realm.URIErrorProto, msg) }

// ThrowURIError returns a thrown URIError with message msg.
func (v *Vm) ThrowURIError(msg string) error { return v.Throw(v.URIError(msg)) }

// NewError returns a thrown error inheriting from proto whose name property is
// name, for error kinds without a prototype of their own (such as DOMException names).
func (v *Vm) NewError(proto Id, name, msg string) error {
	errVal := v.MakeError(proto, msg)
	v.DefineHidden(errVal.Obj(), v.Names.Name, v.StrVal(name))
	return v.Throw(errVal)
}

// ErrorValue returns the JavaScript value for err: the thrown value of a
// *RuntimeError, or a new Error carrying err's text for any other error.
func (v *Vm) ErrorValue(err error) Value {
	if re, ok := err.(*RuntimeError); ok {
		return re.Val
	}
	return v.MakeError(v.Realm.ErrorProto, err.Error())
}

// ---------- objects and properties ----------

// Obj returns the heap object id, or nil if id does not name an object.
func (v *Vm) Obj(id Id) *Obj {
	if int(id) >= v.Heap.Len() {
		return nil
	}
	return v.Heap.Get(id)
}

// NewPlain allocates an empty ordinary object inheriting from Object.prototype.
func (v *Vm) NewPlain() Id { return v.NewObject() }

// GetObj reads property key of object id along its prototype chain, calling
// getters. A throwing getter reads as undefined.
func (v *Vm) GetObj(id Id, key Atom) Value { return v.getObjProp(id, key) }

// Get reads property key of object id, reporting a throwing getter as an error.
func (v *Vm) Get(id Id, key Atom) (Value, error) {
	r := v.getProp(id, key, ObjValue(id))
	if r.IsErr {
		return UndefValue(), v.Throw(r.Err)
	}
	return r.Value, nil
}

// GetIndex is Get for element idx, whose key is key. A present element of
// an array or arguments object answers from its items, as the element read
// op reads it; anything else, holes included, goes through Get.
func (v *Vm) GetIndex(id Id, idx int, key Atom) (Value, error) {
	// Read a present element straight from the items.
	obj := v.Heap.Get(id)
	if (obj.Kind == ObjArray || obj.Kind == ObjArguments) && idx < len(obj.Items) {
		if el := obj.Items[idx]; el.Kind != KindUninit {
			return el, nil
		}
	}
	return v.Get(id, key)
}

// SetProp assigns key on object id as an assignment expression does, running
// setters and honoring non-writable properties.
func (v *Vm) SetProp(id Id, key Atom, val Value) error {
	if r := v.setProp(id, key, val); r.IsErr {
		return v.Throw(r.Err)
	}
	return nil
}

// AssignRecord sets each enumerable own property of src on object t, as
// Object.assign copies a source, when src is an ordinary object whose
// enumerable properties are all data properties under non-index string
// keys. Its table order is then its key order and no getter can run, so
// one pass over the table replaces listing the keys and looking each up.
// Each value is checked with RejectCircular under label before it is set.
// The caller has ruled out setters on t's chain, so setting runs no
// program code. It reports false, copying nothing, for any other src.
func (v *Vm) AssignRecord(t, src Id, label string) (bool, error) {
	// Qualify the source before copying anything.
	obj := v.Heap.Get(src)
	if obj.Kind != ObjOrdinary {
		return false, nil
	}
	for i := range obj.Props.List {
		p := &obj.Props.List[i]
		if p.Flags&PropEnumerable == 0 {
			continue
		}
		if p.IsAccessor() || v.Atoms.IsSymbol(p.Key) {
			return false, nil
		}
		if _, ok := v.Atoms.AtomIndex(p.Key); ok {
			return false, nil
		}
	}

	// Set each in table order. A set can grow a table, so the source is
	// read again for each property; it keeps its length, since only t
	// gains keys and t is src only when every key is already present.
	n := len(obj.Props.List)
	for i := range n {
		p := v.Heap.Get(src).Props.List[i]
		if p.Flags&PropEnumerable == 0 {
			continue
		}
		if err := v.RejectCircular(t, p.Value, label); err != nil {
			return true, err
		}
		if err := v.SetProp(t, p.Key, p.Value); err != nil {
			return true, err
		}
	}
	return true, nil
}

// defineOwn creates or replaces own property key of object id as a data property.
func (v *Vm) defineOwn(id Id, key Atom, val Value, flags PropFlags) {
	// Redefining a protector slot makes the protector read it again.
	v.rewalk(id, key)
	v.markContained(val)
	obj := v.Heap.Get(id)
	v.Heap.ownProps(obj)
	if p, ok := obj.Props.Get(key); ok {
		*p = Prop{Key: key, Value: val, Flags: flags}
	} else {
		v.Heap.pushProp(&obj.Props, key, val, flags)
	}
	v.reshape(obj)
}

// Define creates or replaces an enumerable, writable, configurable own property.
func (v *Vm) Define(id Id, key Atom, val Value) { v.defineOwn(id, key, val, PropDefault) }

// DefineNew appends an enumerable, writable, configurable own property that
// object id does not have yet, such as one the caller just allocated. It
// skips Define's key lookup; a key already present would be listed twice.
func (v *Vm) DefineNew(id Id, key Atom, val Value) {
	v.markContained(val)
	obj := v.Heap.Get(id)
	v.Heap.pushProp(&obj.Props, key, val, PropDefault)
	v.reshape(obj)
}

// DefineFresh gives object id, which the caller just allocated as an
// ordinary object or array and has not given key, the enumerable, writable,
// configurable data property key = val. It is DefineOwnProperty with a full
// data descriptor minus the checks such an object passes: it refuses a
// circular value the same way, fills an array's index within its items in
// place, and appends any other key without a lookup. No protector is a fresh
// object, so it skips the protector guard.
func (v *Vm) DefineFresh(id Id, key Atom, val Value) error {
	// Refuse a value that would make id reachable from itself.
	label := "Object assignment result"
	if v.Heap.Get(id).Kind == ObjArray {
		label = "Array assignment result"
	}
	if err := v.RejectCircular(id, val, label); err != nil {
		return err
	}

	// An array's index fills its hole when in range; a far index takes
	// the full definition, which may store it sparsely.
	obj := v.Heap.Get(id)
	if obj.Kind == ObjArray {
		if idx, ok := v.Atoms.AtomIndex(key); ok {
			if idx >= len(obj.Items) || obj.Items[idx].Kind != KindUninit {
				return v.DefineOwnProperty(id, key, Descriptor{
					Value: val, HasValue: true, Writable: true, HasWritable: true,
					Enumerable: true, HasEnumerable: true, Configurable: true, HasConfigurable: true,
				})
			}
			v.markContained(val)
			obj.Items[idx] = val
			return nil
		}
	}
	v.DefineNew(id, key, val)
	return nil
}

// DefineNewProps appends enumerable, writable, configurable own properties
// keys[i] = vals[i] that object id does not have yet, as DefineNew does for
// one, sizing the list once and taking one new shape. keys and vals have the
// same length; neither is retained.
func (v *Vm) DefineNewProps(id Id, keys []Atom, vals []Value) {
	// Make room for every key, then fill each slot in place.
	v.ReserveProps(id, len(keys))
	obj := v.Heap.Get(id)
	for i, key := range keys {
		v.markContained(vals[i])
		obj.Props.PushNew(key, vals[i], PropDefault)
	}
	v.reshape(obj)
}

// ReserveProps grows object id's property list to hold n more properties,
// so a built-in that defines a known set of them allocates the list once.
func (v *Vm) ReserveProps(id Id, n int) {
	// Detach shared properties first; an empty list takes room from the literal block.
	obj := v.Heap.Get(id)
	v.Heap.ownProps(obj)
	pt := &obj.Props
	if cap(pt.List) == 0 {
		pt.List = v.Heap.literalProps(n)
		return
	}
	if cap(pt.List)-len(pt.List) < n {
		pt.List = v.Heap.growProps(pt.List, n)
	}
}

// DefineHidden creates or replaces a non-enumerable own property, as built-in methods are.
func (v *Vm) DefineHidden(id Id, key Atom, val Value) { v.defineOwn(id, key, val, PropHidden) }

// DefineConst creates or replaces a read-only, non-enumerable,
// non-configurable own property, as built-in constants such as Math.PI are.
func (v *Vm) DefineConst(id Id, key Atom, val Value) { v.defineOwn(id, key, val, 0) }

// DefineGetter creates or replaces a non-enumerable accessor property with getter fn.
func (v *Vm) DefineGetter(id Id, key Atom, fn Value) {
	// Redefining a protector slot makes the protector read it again.
	v.rewalk(id, key)

	// Build the accessor property, then replace the existing property of that key
	// or append a new one, and reshape the object.
	obj := v.Heap.Get(id)
	v.Heap.ownProps(obj)
	prop := Prop{Key: key, Value: UndefValue(), Flags: PropConfigurable}
	v.Heap.SetAccessor(&prop, &fn, nil)
	v.noteAccessor(key)
	if p, ok := obj.Props.Get(key); ok {
		*p = prop
	} else {
		obj.Props.PushNew(key, UndefValue(), PropConfigurable)
		p, _ := obj.Props.Get(key)
		*p = prop
	}
	v.reshape(obj)
}

// Global defines the global binding name as val for programs loaded afterwards.
func (v *Vm) Global(name string, val Value) {
	a := v.Atoms.Intern(name)
	v.GlobalMap[a] = val
	// Keep an already loaded program's slot in sync.
	for i, g := range v.GlobalNames {
		if g == a && i < len(v.Globals) {
			v.Globals[i] = val
		}
	}
}

// GetGlobal returns the global binding name, or undefined if it is not defined.
func (v *Vm) GetGlobal(name string) Value {
	val, _ := v.LookupGlobal(v.Atoms.Intern(name))
	return val
}

// IterResult allocates an iterator result object { value, done }.
func (v *Vm) IterResult(val Value, done bool) Value { return v.makeIterResult(val, done) }

// ---------- functions ----------

// HostFn is a built-in function written in Go. this is the uninitialized
// value when a constructor is called with new; callee is the function object.
type HostFn func(m *Vm, this Value, args []Value, callee Id) (Value, error)

// FastFn runs the common case of a borrowing host function (see
// NativeData.BorrowsArgs) with no call into any other function, so the
// operand stack it reads args from and out points into stays in place. It
// writes the result to out and reports true, or reports false having changed
// nothing, and the call runs Host. The result never returns through Go's
// result slots: a 16 byte Value written there in narrow stores and read back
// whole cannot forward, which stalled each host call's result copy.
type FastFn func(m *Vm, this Value, args []Value, out *Value) bool

// NativeFunction allocates a function object that runs fn, with the given
// name and length properties and data available through CalleeData. A
// closure fn must not capture an Id or a Value the program can drop: the
// collector cannot see into a Go closure, so such a reference goes in data,
// or in a host object data names whose payload implements RefTracer.
func (v *Vm) NativeFunction(name string, length int, fn HostFn, data Value) Value {
	// Fill a payload carved from the heap's native block and attach it.
	nd := v.Heap.newNative()
	nd.Host, nd.Data, nd.Name, nd.Length = fn, data, name, length
	obj := NewObj(v.Realm.FunctionProto, ObjNative)
	obj.SetNative(nd)
	return ObjValue(v.Alloc(obj))
}

// BorrowArgs sets NativeData.BorrowsArgs on the native function f, which must
// have a host function (see NativeFunction), and returns f. The caller must make sure f's host function meets that field's contract.
func (v *Vm) BorrowArgs(f Value) Value {
	if o := v.Obj(f.Obj()); f.Kind == KindObj && o != nil && o.Native() != nil && o.Native().Host != nil {
		v.Heap.OwnNative(f.Obj()).BorrowsArgs = true
	}
	return f
}

// BorrowsArgs reports whether f is a native function that borrows its
// arguments (see NativeData.BorrowsArgs), so a caller may pass a scratch list
// it reuses once the call returns.
func (v *Vm) BorrowsArgs(f Value) bool {
	if f.Kind != KindObj {
		return false
	}
	o := v.Obj(f.Obj())
	return o != nil && o.Kind == ObjNative && o.Native().BorrowsArgs
}

// SetFast sets NativeData.Fast on the native function f, which must have a
// host function, and returns f. The call instruction runs fast only while f
// also borrows its arguments (see BorrowArgs); fast must meet that field's
// contract.
func (v *Vm) SetFast(f Value, fast FastFn) Value {
	if o := v.Obj(f.Obj()); f.Kind == KindObj && o != nil && o.Native() != nil && o.Native().Host != nil {
		v.Heap.OwnNative(f.Obj()).Fast = fast
	}
	return f
}

// OwnArgs returns a copy of args that stays valid after a call into another
// function. A borrowing host function (see NativeData.BorrowsArgs) passes its
// arguments through OwnArgs before it calls JavaScript or another native.
func (v *Vm) OwnArgs(args []Value) []Value { return v.nativeArgs(args) }

// CalleeData returns the data value a native function was created with.
func (v *Vm) CalleeData(callee Id) Value {
	if o := v.Obj(callee); o != nil && o.Native() != nil {
		return o.Native().Data
	}
	return UndefValue()
}

// Method defines a non-enumerable method name on target and returns the function.
func (v *Vm) Method(target Id, name string, length int, fn HostFn) Value {
	f := v.NativeFunction(name, length, fn, UndefValue())
	v.DefineHidden(target, v.Atoms.Intern(name), f)
	return f
}

// ctorProps is the property room Ctor reserves on a constructor: prototype
// plus up to three statics before the list first grows.
const ctorProps = 4

// Ctor creates the constructor name over prototype proto, links
// proto.constructor back to it, and defines it as a global. fn receives the
// uninitialized value as this when called with new.
func (v *Vm) Ctor(name string, length int, fn HostFn, proto Id, data Value) Value {
	// Create the native function, mark it as a constructor, link it with its
	// prototype in both directions, and define it as a global.
	ctor := v.NativeFunction(name, length, fn, data)
	v.Heap.Get(ctor.Obj()).Flags |= FlagConstructor

	// Room for prototype and a few statics, carved from the literal block,
	// so a constructor's first defines do not reallocate its list.
	v.ReserveProps(ctor.Obj(), ctorProps)
	v.defineOwn(ctor.Obj(), v.Names.Prototype, ObjValue(proto), 0)
	v.DefineHidden(proto, v.Names.Constructor, ctor)
	v.Global(name, ctor)
	return ctor
}

// IsCallable reports whether val is a function.
func (v *Vm) IsCallable(val Value) bool {
	if val.Kind != KindObj {
		return false
	}
	o := v.Obj(val.Obj())
	if o != nil && o.Kind == ObjNamespace {
		return !o.Ns().Root
	}
	if o != nil && o.Kind == ObjProxy {
		return v.IsCallable(v.Unproxied(val))
	}
	return o != nil && (o.Kind == ObjClosure || o.Kind == ObjNative || o.Kind == ObjBound)
}

// SupportedCallback reports whether val may be passed to a built-in as a callback.
func (v *Vm) SupportedCallback(val Value) bool {
	return v.IsCallable(val) && v.Heap.Get(val.Obj()).Flags&FlagNotCallback == 0
}

// TypeOf returns the typeof string of val.
func (v *Vm) TypeOf(val Value) string { return v.typeofStr(val) }

// Truthy implements ECMAScript ToBoolean.
func (v *Vm) Truthy(val Value) bool { return v.truthy(val) }

// Invoke calls f with receiver this and args, returning a thrown value as an error.
func (v *Vm) Invoke(f Value, this Value, args []Value) (Value, error) {
	r := v.Call(f, this, args)
	if r.IsErr {
		return UndefValue(), v.Throw(r.Err)
	}
	return r.Value, nil
}

// InvokeCounted calls f as Invoke does, but as a call from bytecode: a native
// spends NativeFuel once it returns (see CallCounted).
func (v *Vm) InvokeCounted(f Value, this Value, args []Value) (Value, error) {
	r := v.CallCounted(f, this, args)
	if r.IsErr {
		return UndefValue(), v.Throw(r.Err)
	}
	return r.Value, nil
}

// InvokeSettling calls f as Invoke does, but as a settling call (see
// CallSettling).
func (v *Vm) InvokeSettling(f Value, this Value, args []Value) (Value, error) {
	r := v.CallSettling(f, this, args)
	if r.IsErr {
		return UndefValue(), v.Throw(r.Err)
	}
	return r.Value, nil
}

// InvokeSettling2 invokes f with settling semantics and two arguments without
// allocating an argument slice when f is a JS closure.
func (v *Vm) InvokeSettling2(f, this, a0, a1 Value) (Value, error) {
	r := v.CallSettling2(f, this, a0, a1)
	if r.IsErr {
		return UndefValue(), v.Throw(r.Err)
	}
	return r.Value, nil
}

// InvokeAsBuiltin is how a built-in hands its work on to f, as psychoscript's
// invoke does for call, apply and toString's join: the built-in costs a
// native call whether or not it was counted, then f costs a call from
// bytecode, and the built-in's own NativeFuel is not spent again.
func (v *Vm) InvokeAsBuiltin(f Value, this Value, args []Value) (Value, error) {
	v.spend(NativeFuel)
	r, err := v.InvokeCounted(f, this, args)
	if err == nil {
		v.BytecodeBuiltin()
	}
	return r, err
}

// Construct calls f as a constructor with args, as the new operator does.
func (v *Vm) Construct(f Value, args []Value) (Value, error) {
	r := v.construct(f, args)
	if r.IsErr {
		return UndefValue(), v.Throw(r.Err)
	}
	return r.Value, nil
}

// ConstructFor constructs f with args for new target nt, as Reflect.construct
// does; both must be constructors.
func (v *Vm) ConstructFor(f, nt Value, args []Value) (Value, error) {
	r := v.constructFor(f, nt.Obj(), args)
	if r.IsErr {
		return UndefValue(), v.Throw(r.Err)
	}
	return r.Value, nil
}

// ---------- conversions ----------

// toPrimitive implements OrdinaryToPrimitive: it tries valueOf and toString in
// the order given by hint and returns the first primitive result. An opaque
// value stays as it is, as psychoscript's primitive_of keeps it, so that what
// reads it refuses it or converts it without its methods.
func (v *Vm) toPrimitive(val Value, hint Hint) (Value, error) {
	// Primitives are already converted, and a namespace stays as it is for
	// nothing, as psychoscript's primitive_of keeps it.
	if val.Kind != KindObj || v.IsNamespace(val) {
		return val, nil
	}

	// Any other object costs one unit before it converts; an opaque host
	// object then stays as it is and never runs code.
	v.spend(1)
	if v.OpaqueOperand(val) {
		return val, nil
	}
	o := v.Obj(val.Obj())
	if o != nil && o.Flags&FlagOpaque != 0 {
		return v.StaticStr("[object Object]"), nil
	}

	// A Symbol.toPrimitive method decides, given the hint's name.
	exotic, err := v.Get(val.Obj(), SymToPrimitive)
	if err != nil {
		return UndefValue(), err
	}
	if exotic.Kind != KindUndef && exotic.Kind != KindNull {
		return v.exoticPrimitive(val, exotic, hint)
	}

	// A Date's default hint is string, as psychoscript's Date conversion is.
	if hint == HintDefault && o != nil && o.Kind == ObjDate {
		hint = HintString
	}

	// Otherwise valueOf and toString are tried in the hint's order.
	order := [2]Atom{v.Names.ValueOf, v.Names.ToString}
	if hint == HintString {
		order = [2]Atom{v.Names.ToString, v.Names.ValueOf}
	}
	for _, key := range order {
		fn, err := v.Get(val.Obj(), key)
		if err != nil {
			return UndefValue(), err
		}
		if !v.IsCallable(fn) {
			continue
		}
		r := v.callShared(fn, val, nil)
		if r.IsErr {
			return UndefValue(), v.Throw(r.Err)
		}
		if r.Value.IsPrimitive() {
			return r.Value, nil
		}
	}
	return UndefValue(), v.ThrowTypeError(errNoPrimitive)
}

// errNoPrimitive is psychoscript's message when an object has no primitive.
const errNoPrimitive = "Cannot convert object to primitive value."

// exoticPrimitive calls an object's Symbol.toPrimitive method f with the
// hint's name; the result must be a primitive.
func (v *Vm) exoticPrimitive(val, f Value, hint Hint) (Value, error) {
	// The method must be callable and its result a primitive, and the hint is
	// passed to it by name.
	if !v.IsCallable(f) {
		return UndefValue(), v.ThrowTypeError("Symbol.toPrimitive must be a function.")
	}
	names := [...]string{HintDefault: "default", HintNumber: "number", HintString: "string"}
	r := v.callShared(f, val, []Value{v.StaticStr(names[hint])})
	if r.IsErr {
		return UndefValue(), v.Throw(r.Err)
	}
	res := r.Value
	if !res.IsPrimitive() {
		return UndefValue(), v.ThrowTypeError(errNoPrimitive)
	}
	return res, nil
}

// ToNumber implements ECMAScript ToNumber, calling valueOf/toString on objects.
func (v *Vm) ToNumber(val Value) (float64, error) {
	// A number converts to itself; comparator and callback results usually are.
	if val.Kind == KindNum {
		return val.Num, nil
	}

	// An opaque value converts without a call or a unit, as psychoscript's
	// number_of has it: never a number.
	if v.OpaqueOperand(val) {
		return math.NaN(), nil
	}

	// Reduce the value to a primitive, then convert it to a number. A thrown
	// conversion becomes a Go error.
	prim, err := v.toPrimitive(val, HintNumber)
	if err != nil {
		return 0, err
	}
	n, thrown := v.toNumber(prim)
	if thrown != nil {
		return 0, v.Throw(*thrown)
	}
	return n, nil
}

// ToString implements ECMAScript ToString, calling toString/valueOf on objects.
func (v *Vm) ToString(val Value) (string, error) {
	// An opaque value converts to its text without a call or a unit, as
	// psychoscript's string_of has it.
	prim := val
	if !v.OpaqueOperand(val) {
		// Reduce the value to a primitive first. A thrown conversion becomes
		// a Go error.
		var err error
		prim, err = v.toPrimitive(val, HintString)
		if err != nil {
			return "", err
		}
	}

	// Convert the primitive, or the opaque value, to text.
	s, thrown := v.toStringText(prim)
	if thrown != nil {
		return "", v.Throw(*thrown)
	}
	return s, nil
}

// BigOf returns the value of a BigInt Value, whether host-created or interned.
// Non-BigInt values yield zero.
func (v *Vm) BigOf(val Value) BigNum {
	// Non-BigInts are zero. A host-created BigInt carries its value, and otherwise
	// it is an inline small value or an interned heap object.
	if val.Kind != KindBig {
		return BigNum{}
	}
	if n, ok := InlineBig(val); ok {
		return BigSmall(n)
	}
	if o := v.Obj(val.Obj()); o != nil && o.BigInt() != nil {
		return BigNum{large: o.BigInt()}
	}
	return BigNum{}
}

// ToBigInt implements ECMAScript ToBigInt.
func (v *Vm) ToBigInt(val Value) (BigNum, error) {
	prim, err := v.toPrimitive(val, HintNumber)
	if err != nil {
		return BigNum{}, err
	}
	switch prim.Kind {
	case KindBig:
		return v.BigOf(prim), nil
	case KindBool:
		if prim.Bool {
			return BigSmall(1), nil
		}
		return BigSmall(0), nil
	case KindStr:
		text := v.Atoms.Get(prim.Str())
		if b, ok := ParseBig(text); ok {
			return b, nil
		}
		return BigNum{}, v.Throw(v.SyntaxError("Cannot convert " + text + " to a BigInt"))
	case KindNum:
		return BigNum{}, v.ThrowTypeError("Cannot convert " + formatJSNumber(prim.Num) + " to a BigInt")
	default:
		s, _ := v.toStringText(prim)
		if prim.Kind == KindSym {
			s = "Symbol"
		}
		return BigNum{}, v.ThrowTypeError("Cannot convert " + s + " to a BigInt")
	}
}

// ---------- promises ----------

// Fulfill fulfills pending promise p with val.
func (v *Vm) Fulfill(p Id, val Value) { v.ResolvePromise(p, val) }

// Reject rejects pending promise p with reason.
func (v *Vm) Reject(p Id, reason Value) { v.RejectPromise(p, reason) }

// isPromise reports whether val is a promise object.
func (v *Vm) isPromise(val Value) bool {
	if val.Kind != KindObj {
		return false
	}
	o := v.Obj(val.Obj())
	return o != nil && o.Kind == ObjPromise && o.Promise() != nil
}

// ResolveWith resolves p with val as a promise resolve function does: a
// promise or thenable is adopted, anything else fulfills p.
func (v *Vm) ResolveWith(p Id, val Value) {
	// A non-object fulfills the promise. An object cannot resolve to itself, and a
	// failing then lookup rejects the promise.
	// A namespace reference is never a thenable: its then is a path.
	if val.Kind != KindObj || v.IsNamespace(val) {
		v.ResolvePromise(p, val)
		return
	}
	if val.Obj() == p {
		v.RejectPromise(p, v.TypeError("Chaining cycle detected for promise #<Promise>"))
		return
	}

	// Fast path: plain ordinary object inheriting from Object.prototype with
	// no own or inherited "then" resolves directly in one lookup.
	if obj := v.Heap.Get(val.Obj()); obj.Kind == ObjOrdinary && obj.Proto == v.Realm.ObjectProto {
		if obj.Props.Find(v.Names.Then) < 0 && v.Heap.Get(v.Realm.ObjectProto).Props.Find(v.Names.Then) < 0 {
			v.ResolvePromise(p, val)
			return
		}
	}

	// As in psychoscript, a then the program defines as a getter is read
	// in the job, not now; the job's Then is left undefined.
	if v.ProgramGetter(val.Obj(), v.Names.Then) {
		v.EnqueueJob(ThenableJob(p, val, UndefValue()))
		return
	}
	r := v.getProp(val.Obj(), v.Names.Then, val)
	if r.IsErr {
		v.RejectPromise(p, r.Err)
		return
	}
	then := r.Value
	if !v.IsCallable(then) {
		v.ResolvePromise(p, val)
		return
	}

	// Any thenable, a built-in promise too, is adopted from a microtask that
	// calls its then, as psychoscript's resolve_promise does.
	v.EnqueueJob(ThenableJob(p, val, then))
}

// runThenableJob runs NewPromiseResolveThenableJob: it calls
// then(resolve, reject) on the thenable, and a synchronous throw rejects
// unless a resolver already ran. A job with no Then reads the thenable's
// program getter for it first: a throw rejects p, and a then that is not
// callable fulfills p with the thenable itself.
func (v *Vm) runThenableJob(job *Job) {
	// A built-in promise with the intrinsic then settles the promise from
	// its own reaction, with no call.
	p, thenable, then := job.Thenable()
	if then.Kind == KindObj && then.Obj() == v.Realm.PromiseThen && v.isPromise(thenable) {
		v.PerformThen(thenable.Obj(), Reaction{Kind: ReactionResolve, Target: p})
		return
	}

	// Make the resolvers, and read the then getter when the job has none.
	resolve, reject := v.CreateResolvers(p)
	if then.Kind == KindUndef {
		r := v.getProp(thenable.Obj(), v.Names.Then, thenable)
		if r.IsErr {
			v.Call(reject, UndefValue(), []Value{r.Err})
			return
		}
		if !v.IsCallable(r.Value) {
			v.fulfillPromise(p, thenable)
			return
		}
		then = r.Value
	}

	// Call then with the resolvers, as a settling call.
	if r := v.CallSettling(then, thenable, []Value{resolve, reject}); r.IsErr {
		v.Call(reject, UndefValue(), []Value{r.Err})
	}
}

// CreateResolvers returns resolve and reject functions for p. Only the first
// call to either has an effect.
func (v *Vm) CreateResolvers(p Id) (resolve, reject Value) {
	// Make the pair sharing one slab-allocated settled flag. Each keeps p in
	// its data, where the collector and a snapshot see it, not in a closure.
	settled := v.Heap.allocSettled()
	var pair [2]Value
	for i, kind := range [2]ResolverKind{ResolverResolve, ResolverReject} {
		nd := v.Heap.newNative()
		nd.Host = kind.host()
		nd.Data = ObjValue(p)
		nd.Length = 1
		nd.BorrowsArgs = true
		nd.Resolver = kind
		nd.Settled = settled
		obj := NewObj(v.Realm.FunctionProto, ObjNative)
		obj.SetNative(nd)
		pair[i] = ObjValue(v.Alloc(obj))
	}
	return pair[0], pair[1]
}

// resolvePromiseFn is a promise's resolve function. CalleeData is the promise.
func resolvePromiseFn(m *Vm, _ Value, args []Value, callee Id) (Value, error) {
	if m.settleOnce(callee) {
		m.ResolveWith(m.CalleeData(callee).Obj(), Arg(args, 0))
	}
	return UndefValue(), nil
}

// rejectPromiseFn is a promise's reject function. CalleeData is the promise.
func rejectPromiseFn(m *Vm, _ Value, args []Value, callee Id) (Value, error) {
	if m.settleOnce(callee) {
		m.RejectPromise(m.CalleeData(callee).Obj(), Arg(args, 0))
	}
	return UndefValue(), nil
}

// settleOnce marks the resolver pair of callee settled, and reports whether
// this call is the first to do so.
func (v *Vm) settleOnce(callee Id) bool {
	settled := v.Heap.Get(callee).Native().Settled
	first := !*settled
	*settled = true
	return first
}

// NewCombHost allocates an ObjHost backed by a slab-carved CombState.
func (v *Vm) NewCombHost(kind CombKind, out Id, results []Value, remaining int, anyReject func(*Vm, []Value) Value) Id {
	st := v.Heap.newCombState()
	*st = CombState{Kind: kind, Out: out, Results: results, Remaining: remaining, AnyReject: anyReject}
	return v.NewHost(NoID, st)
}

// PromiseResolve implements Promise.resolve: promises are returned as is and
// any other value is wrapped in a promise resolved with it.
func (v *Vm) PromiseResolve(val Value) Id {
	if v.isPromise(val) {
		return val.Obj()
	}
	p := v.NewPromise()
	v.ResolveWith(p, val)
	return p
}

// PerformThen registers reaction on promise p and marks p as handled.
func (v *Vm) PerformThen(p Id, reaction Reaction) {
	if o := v.Obj(p); o != nil && o.Promise() != nil {
		o.Promise().Handled = true
	}
	v.AddReaction(p, reaction)
}

// RunJobs runs queued microtasks, including any they enqueue, until the queue
// is empty. It returns an error only when the run hits a fatal condition.
func (v *Vm) RunJobs() error {
	// Called by the host, the loop's top is a safe point.
	prev := v.enterSafe(0)
	defer func() { v.gc.safe = prev }()
	for v.Jobs.Len() > 0 {
		v.nextJob()
		if v.gc.wanted {
			v.safePoint()
		}
		var thrown Value
		v.runJob(v.Jobs.Take(), &thrown)
		v.Jobs.Release()
		if v.Fatal != nil {
			return fmt.Errorf("%s", v.Fatal.Message)
		}
	}
	return nil
}

// RunJobsUntil runs queued promise jobs, oldest first, while p is a pending
// promise, as psychoscript's driver does: each job costs a unit, and it stops
// at the program's outcome and leaves later jobs queued. A p that is not a promise runs none.
//
// A fatal stop already recorded, such as a limit reached in the native call
// that finished the program, is the run's error: a limit stop ends the run
// even when the program finished after it.
func (v *Vm) RunJobsUntil(p Value) error {
	// A recorded fatal stop wins over any program outcome.
	if v.Fatal != nil {
		return fmt.Errorf("%s", v.Fatal.Message)
	}

	// The call that gave p has ended, whether it left jobs or not.
	v.nextJob()

	// Drain jobs until the promise settles or the queue empties.
	if p.Kind != KindObj {
		return nil
	}
	pd := v.Heap.Get(p.Obj()).Promise()
	if pd == nil {
		return nil
	}
	prev := v.enterSafe(0)
	v.driveUntil = append(v.driveUntil, p.Obj())
	defer func() {
		v.driveUntil = v.driveUntil[:len(v.driveUntil)-1]
		v.gc.safe = prev
	}()
	for pd.Status == PromisePending && v.Jobs.Len() > 0 {
		// Between jobs the loop holds only p, which driveUntil roots.
		v.nextJob()
		if v.gc.wanted {
			v.safePoint()
		}
		// Each job costs the driver's unit, as in drive.
		job := v.Jobs.Take()
		if v.tickDue() {
			if errVal := v.tick(); errVal != nil {
				v.dropJob(job)
				if v.Fatal != nil {
					return fmt.Errorf("%s", v.Fatal.Message)
				}
				return v.Throw(*errVal)
			}
		}
		var thrown Value
		threw := v.runJob(job, &thrown)
		v.Jobs.Release()
		if v.Fatal != nil {
			return fmt.Errorf("%s", v.Fatal.Message)
		}
		if threw && v.IsInterrupted() {
			return v.Throw(thrown)
		}
	}
	return nil
}

// ---------- host built-in helpers ----------

// BigVal returns a BigInt Value for b: inline when b fits an int64,
// otherwise the VM's interned heap object for b's value.
func (v *Vm) BigVal(b BigNum) Value {
	if n, ok := b.Int64(); ok {
		return BigInt64Value(n)
	}
	return v.bigVal(b.large)
}

// BigInline marks a BigInt Value whose payload is inline rather than a heap
// BigInt object; BigInt64Value describes the encoding.
const BigInline Id = 1 << 31

// InlineBig decodes the integer an inline BigInt Value stores; ok is false for
// one that references a heap object. Num holds a wide value's bits and is
// zero for one in the 31 bit range, which the Obj field holds alone.
func InlineBig(val Value) (n int64, ok bool) {
	// A heap BigInt has the marker bit clear.
	id := val.Obj()
	if id&BigInline == 0 {
		return 0, false
	}

	// A wide value reads from Num, a narrow one from the id's low 31 bits.
	if b := math.Float64bits(val.Num); b != 0 {
		return int64(b), true
	}
	return int64(int32(id<<1) >> 1), true
}

// Methods defines each method in specs on target as a non-enumerable property.
func (v *Vm) Methods(target Id, specs []MethodSpec) {
	v.ReserveProps(target, len(specs))
	for _, s := range specs {
		f := v.Method(target, s.Name, s.Length, s.Fn)
		if s.BorrowsArgs {
			v.BorrowArgs(f)
			v.Heap.OwnNative(f.Obj()).Fast = s.Fast
		}
	}
}

// Plain allocates an empty ordinary object inheriting from proto.
func (v *Vm) Plain(proto Id) Id {
	id, _ := v.newObject(proto, ObjOrdinary)
	return id
}

// ChargeHeap adds n bytes of host allocation to the heap meter, if metering.
func (v *Vm) ChargeHeap(n uint64) { v.chargeHeap(n) }

// IsArray reports whether val is an Array object.
func (v *Vm) IsArray(val Value) bool {
	if val.Kind != KindObj {
		return false
	}
	o := v.Obj(val.Obj())
	return o != nil && o.Kind == ObjArray
}

// ToPrimitive converts val to a primitive, calling valueOf/toString on objects
// in the order given by hint.
func (v *Vm) ToPrimitive(val Value, hint Hint) (Value, error) { return v.toPrimitive(val, hint) }

// ProtoOf returns the prototype methods are looked up on for val: the object's
// own prototype, or the realm prototype of a primitive's type. Nullish values,
// and primitives whose prototype is not installed, yield NoID.
func (v *Vm) ProtoOf(val Value) Id {
	switch val.Kind {
	case KindObj:
		if o := v.Obj(val.Obj()); o != nil {
			return o.Proto
		}
		return NoID
	case KindStr:
		return v.Realm.StringProto
	case KindNum:
		return v.Realm.NumberProto
	case KindBool:
		return v.Realm.BooleanProto
	case KindSym:
		return v.Realm.SymbolProto
	case KindBig:
		return v.Realm.BigIntProto
	default:
		return NoID
	}
}

// CallMethod looks up method name on recv, which may be a primitive, and
// calls it with recv as the receiver.
func (v *Vm) CallMethod(recv Value, name string, args ...Value) (Value, error) {
	fn, err := v.MethodOf(recv, name)
	if err != nil {
		return UndefValue(), err
	}
	if !v.IsCallable(fn) {
		return UndefValue(), v.ThrowTypeError(name + " is not a function.")
	}
	return v.Invoke(fn, recv, args)
}

// MethodOf reads member name of recv, which may be a primitive, as a method
// call does: from the object itself or a primitive's prototype, refusing
// null and undefined.
func (v *Vm) MethodOf(recv Value, name string) (Value, error) {
	// Look the method up on the object itself or, for a primitive, on its
	// prototype, rejecting null and undefined receivers.
	if recv.IsNullish() {
		return UndefValue(), v.ThrowTypeError("Cannot read properties of " + nullishName(recv) + " (reading '" + name + "').")
	}
	key := v.Atoms.Intern(name)
	var fn Value
	if recv.Kind == KindObj {
		f, err := v.Get(recv.Obj(), key)
		if err != nil {
			return UndefValue(), err
		}
		fn = f
	} else {
		proto := v.ProtoOf(recv)
		if proto != NoID {
			r := v.getProp(proto, key, recv)
			if r.IsErr {
				return UndefValue(), v.Throw(r.Err)
			}
			fn = r.Value
		}
	}
	return fn, nil
}

// NotAFunction throws the TypeError for a native calling a value that is not
// callable, named by the program call that entered the native, as
// psychoscript's call_op names a call a native frame makes.
func (v *Vm) NotAFunction() error {
	return v.Throw(v.notAFunction())
}

// NewExoticIter allocates a live iterator over the elements of target that
// inherits from Iterator.prototype.
func (v *Vm) NewExoticIter(target Id, kind IterKind) Value {
	id, obj := v.newObject(v.Realm.IterProto, ObjExoticIter)
	obj.SetExotic(&ExoticIterData{Target: target, Kind: kind})
	return ObjValue(id)
}

// AsBytes describes the bytes of a Uint8Array or Buffer view. Buf aliases the
// shared storage, so writes through it are visible to every view.
func (v *Vm) AsBytes(id Id) (*BytesData, bool) {
	// Only a Uint8Array or Buffer view over a live storage object has bytes.
	o := v.Obj(id)
	if o == nil || o.Kind != ObjBytes || o.Bytes() == nil || o.Bytes().Elem != BytesElemUint8 {
		return nil, false
	}
	view := *o.Bytes()
	store := v.Obj(view.Store)
	if store == nil || store.Kind != ObjStorage {
		return nil, false
	}
	return &BytesData{Buf: store.Storage(), Offset: view.Start, Length: view.Len, IsBuffer: view.Buffer, Store: view.Store}, true
}

// NewStorage allocates a storage object owning data. Its Proto names the
// ArrayBuffer that owns the storage once one exists, as psychoscript's
// array_buffer_of records it, so every view's buffer is the same object. The
// heap meter is charged one unit per byte here, once per store, as heap.rs
// counts a storage once for every view and ArrayBuffer that shares it.
func (v *Vm) NewStorage(data []byte) Id {
	v.chargeHeap(uint64(len(data)))
	store := NewObj(NoID, ObjStorage)
	if data != nil {
		sb := &v.Heap.storageSlab.carve(1)[:1][0]
		sb.b = data
		store.Payload = sb
	}
	return v.Alloc(store)
}

// AllocBytes returns a zeroed byte slice of length and capacity n, carved from
// the heap byte slab when n is small.
func (v *Vm) AllocBytes(n int) []byte {
	return v.Heap.allocBytes(n)
}

// NewBytes allocates a Uint8Array, or a Buffer when isBuffer is set, owning data.
func (v *Vm) NewBytes(data []byte, isBuffer bool) Value {
	return v.NewBytesView(v.NewStorage(data), 0, len(data), isBuffer)
}

// NewBytesObj allocates an ObjBytes view with prototype proto and slab-carved
// BytesView payload.
func (v *Vm) NewBytesObj(proto Id, view BytesView) Value {
	// Carve a BytesView payload from bytesSlab and allocate the view object.
	bv := &v.Heap.bytesSlab.carve(1)[:1][0]
	*bv = view
	obj := NewObj(proto, ObjBytes)
	obj.Payload = bv
	return ObjValue(v.Alloc(obj))
}

// NewBytesView allocates a Uint8Array, or a Buffer when isBuffer is set, over
// length bytes of the storage object store starting at byte offset start.
func (v *Vm) NewBytesView(store Id, start, length int, isBuffer bool) Value {
	// Buffers use the Buffer prototype once it is installed and other views use
	// the Uint8Array prototype.
	proto := v.Realm.BytesProtos[BytesElemUint8]
	if isBuffer && v.Realm.BufferProto != NoID {
		proto = v.Realm.BufferProto
	}
	return v.NewBytesObj(proto, BytesView{Store: store, Start: start, Len: length, Buffer: isBuffer, Elem: BytesElemUint8})
}

// NewDecoder allocates an ObjDecoder with a slab-carved DecoderData payload.
func (v *Vm) NewDecoder(encoding string, fatal, ignoreBOM bool) Id {
	dd := &v.Heap.decoderSlab.carve(1)[:1][0]
	*dd = DecoderData{Encoding: encoding, Fatal: fatal, IgnoreBOM: ignoreBOM}
	return v.Alloc(Obj{Proto: v.Realm.DecoderProto, Kind: ObjDecoder, Payload: dd})
}

// KeyAtomFast looks up the interned atom of string id without allocating,
// reporting false when the string is a rope or not yet interned.
func (v *Vm) KeyAtomFast(id StrID) (Atom, bool) {
	return v.Atoms.keyAtom(id)
}

// ArraysWalked reports whether Array.prototype[Symbol.iterator] and
// Iterator.prototype.next are still their unmodified built-in originals.
func (v *Vm) ArraysWalked() bool {
	return v.arraysWalked()
}

// StrValASCIIBytes allocates a VM string from pure-ASCII bytes b using the
// short-text slab when small, enforcing string limits and heap metering.
func (v *Vm) StrValASCIIBytes(b []byte) Value {
	if len(b) == 1 && int(b[0]) < len(v.CharVals) {
		return v.CharVals[b[0]]
	}
	if v.Atoms.Len() >= v.caps.strings {
		v.stringsFull()
	}
	v.chargeHeap(stringBytes + 2*uint64(len(b)))
	return StrValue(v.Atoms.allocASCIIBytes(b))
}

// StrValCopy allocates a VM string detached from s using the short-text slab
// when small, enforcing string limits and heap metering.
func (v *Vm) StrValCopy(s string) Value {
	if len(s) == 1 && int(s[0]) < len(v.CharVals) {
		return v.CharVals[s[0]]
	}
	if v.Atoms.Len() >= v.caps.strings {
		v.stringsFull()
	}
	v.chargeHeap(stringBytes + 2*uint64(len(s)))
	return StrValue(v.Atoms.allocCopy(s))
}
