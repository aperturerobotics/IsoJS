package vmcore

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"unicode/utf16"

	"github.com/aperturerobotics/isojs/object"
	"github.com/aperturerobotics/isojs/value"
)

// Members of the NativeOpCallbacks family that call program accessors.
const (
	// SubGetterMethod calls a program getter for a method read and leaves the
	// method beneath its receiver, for the call that follows.
	SubGetterMethod uint16 = 8
	// SubSetter calls a program setter and gives the assigned value.
	SubSetter uint16 = 9
	// SubCopy copies properties, calling program getters and setters as it
	// meets them.
	SubCopy uint16 = 10
	// SubSetterDrop calls a program setter and leaves no value.
	SubSetterDrop uint16 = 11
)

// Copy modes, held in a copy frame's mode slot.
const (
	// CopyAssign is Object.assign: each value is read, then written to the
	// target through its chain, calling program setters it meets.
	CopyAssign = 0
	// CopySpread is an object spread: values are defined on the target, which
	// stays below the frame, and the frame leaves no value.
	CopySpread = 1
	// CopyEntries is Object.entries: each string key's [key, value] pair is
	// appended to the target array.
	CopyEntries = 2
	// CopyValues is Object.values: each string key's value is appended to
	// the target array.
	CopyValues = 3
	// CopyRest is an object rest pattern: values are defined on the target,
	// which is the frame's value; excluded keys are left out.
	CopyRest = 4
)

// Copy frame slots.
const (
	copySlotMode     = 0
	copySlotTarget   = 1
	copySlotSources  = 2
	copySlotSourceI  = 3
	copySlotKeys     = 4
	copySlotKeyI     = 5
	copySlotExcluded = 6
	copySlotCalling  = 7

	// CopySlots is the number of slots a copy frame needs.
	CopySlots = 8
)

// What a copy frame's pending call is for, held in its calling slot.
const (
	copyCallNone   = 0
	copyCallGetter = 1
	copyCallSetter = 2
)

// Labels display shows in place of a program accessor's value.
const (
	// LabelGetter is a program accessor with only a getter.
	LabelGetter = "[Getter]"
	// LabelSetter is a program accessor with only a setter.
	LabelSetter = "[Setter]"
	// LabelGetterSetter is a program accessor with both halves.
	LabelGetterSetter = "[Getter/Setter]"
)

// Fixed messages of descriptor validation and definition.
const (
	descriptorBothMessage    = "Invalid property descriptor. Cannot both specify accessors and a value or writable attribute."
	elementAccessorMessage   = "Accessor properties are not supported on array elements; store the value or use a plain object."
	elementAttributesMessage = "Array elements share their attributes; only writable, enumerable and configurable equal to the array's are supported."
	readOnlyLengthMessage    = "Making an array's length read-only is not supported; use Object.freeze."
)

// ErrReadAhead is the error a restartable built-in's body fails with when it
// met program getters not read yet: they are left in VM.ReadRequest, and the
// built-in runs again from the start once they are read.
var ErrReadAhead = errors.New("isojs: program getters must be read ahead")

// MissingRead is a program getter a built-in met but has not read yet.
type MissingRead struct {
	// Receiver is the value the program getter is read from.
	Receiver value.Value
	// Key is the property key of the getter.
	Key object.Atom
}

// addMissing appends a read to list unless it is there already.
func (vm *VM) addMissing(list []MissingRead, receiver value.Value, key object.Atom) []MissingRead {
	for _, m := range list {
		if m.Key == key && vm.SameValue(m.Receiver, receiver) {
			return list
		}
	}
	return append(list, MissingRead{Receiver: receiver, Key: key})
}

// ---------------------------------------------------------------------------
// Descriptors
// ---------------------------------------------------------------------------

// boolOr returns *b, or fallback when b is nil.
func boolOr(b *bool, fallback bool) bool {
	if b != nil {
		return *b
	}
	return fallback
}

// valueOr returns *v, or fallback when v is nil.
func valueOr(v *value.Value, fallback value.Value) value.Value {
	if v != nil {
		return *v
	}
	return fallback
}

// ---------------------------------------------------------------------------
// Halves and companions
// ---------------------------------------------------------------------------

// RestrictedAccessor is both halves of Function.prototype's caller and
// arguments: it always throws.
func RestrictedAccessor(vm *VM, _ value.Value, _ []value.Value, _ value.Id) Result {
	return ErrResult(vm.restrictedError())
}

// companionGet is a built-in accessor's getter as a program sees it.
func companionGet(vm *VM, this value.Value, _ []value.Value, callee value.Id) Result {
	key := vm.companionKey(callee)
	v := vm.CompanionValue(this, key)
	if v.Kind == value.KindUninit {
		return ErrResult(vm.companionError(NoObject, key, this))
	}
	return OkResult(v)
}

// companionSet is a built-in accessor's absent setter as a program sees it.
func companionSet(vm *VM, _ value.Value, _ []value.Value, callee value.Id) Result {
	return ErrResult(vm.ThrownValue(vm.getterOnlyError(vm.companionKey(callee))))
}

// companionKey returns the key a companion was made for, held in its data.
func (vm *VM) companionKey(callee value.Id) object.Atom {
	if n, ok := vm.Heap[callee].Kind.(*object.KindNative); ok && n.Data.Kind == value.KindNum {
		return object.Atom(n.Data.Num)
	}
	return 0
}

// NewCompanions makes the getter and setter a program sees for the built-in
// accessor key.
func (vm *VM) NewCompanions(key object.Atom) (get, set value.Value) {
	data := value.NumVal(float64(key))
	get = value.ObjVal(vm.NewNative(companionGet, data, vm.Strings.InternStatic("get "+vm.KeyText(key)), 0))
	set = value.ObjVal(vm.NewNative(companionSet, data, vm.Strings.InternStatic("set "+vm.KeyText(key)), 1))
	return get, set
}

// NewPair allocates the accessor object holding getter and setter.
func (vm *VM) NewPair(getter, setter value.Value) value.Value {
	return value.ObjVal(vm.Alloc(object.NewObj(nil, &object.KindAccessor{Accessor: &object.Accessor{Get: getter, Set: setter}})))
}

// Pair returns the halves held by an accessor object, or two undefined.
func (vm *VM) Pair(v value.Value) object.Accessor {
	if id, ok := v.AsObj(); ok && int(id) < len(vm.Heap) {
		if k, ok := vm.Heap[id].Kind.(*object.KindAccessor); ok && k.Accessor != nil {
			return *k.Accessor
		}
	}
	return object.Accessor{Get: value.Undef(), Set: value.Undef()}
}

// nativeOf returns the native function object v is, if it is one.
func (vm *VM) nativeOf(v value.Value) (*object.KindNative, bool) {
	id, ok := v.AsObj()
	if !ok || int(id) >= len(vm.Heap) {
		return nil, false
	}
	n, ok := vm.Heap[id].Kind.(*object.KindNative)
	return n, ok
}

// IsRestricted reports whether v is the restricted accessor half.
func (vm *VM) IsRestricted(v value.Value) bool {
	n, ok := vm.nativeOf(v)
	return ok && sameNative(n.F, RestrictedAccessor)
}

// IsCompanion reports whether v is a built-in half rather than a program
// function: a companion or the restricted accessor.
func (vm *VM) IsCompanion(v value.Value) bool {
	n, ok := vm.nativeOf(v)
	return ok && (sameNative(n.F, companionGet) || sameNative(n.F, companionSet) || sameNative(n.F, RestrictedAccessor))
}

// IsProgramHalf reports whether an accessor half is a program function,
// which only program code may call.
func (vm *VM) IsProgramHalf(v value.Value) bool {
	return v.Kind == value.KindObj && !vm.IsCompanion(v)
}

// IsProgramAccessor reports whether an accessor property's value has a
// program half.
func (vm *VM) IsProgramAccessor(pairVal value.Value) bool {
	a := vm.Pair(pairVal)
	return vm.IsProgramHalf(a.Get) || vm.IsProgramHalf(a.Set)
}

// AccessorRead reads an accessor property met on receiver's chain. A program
// getter is left in GetterHit under OpAccess, or given from the read-ahead
// table; failing that it reads as undefined and is recorded as missing
// (inside WithReads, or when restartable) or else as a fault.
func (vm *VM) AccessorRead(pairVal, receiver value.Value, key object.Atom) value.Value {
	a := vm.Pair(pairVal)
	switch {
	case a.Get.Kind == value.KindUndef:
		return value.Undef()
	case vm.IsRestricted(a.Get):
		vm.RestrictedHit = true
		return value.Uninit()
	case vm.IsCompanion(a.Get):
		return vm.CompanionValue(receiver, key)
	case vm.OpAccess:
		vm.GetterHit = a.Get
		return value.Undef()
	}
	return vm.programRead(receiver, key)
}

// programRead is a program getter's value for a built-in: read ahead, or
// undefined and recorded as missing; outside WithReads and restartable
// built-ins, a fault.
func (vm *VM) programRead(receiver value.Value, key object.Atom) value.Value {
	if v, ok := vm.Reads.lookup(vm, receiver, key); ok {
		return v
	}
	switch {
	case vm.Reads.Depth > 0:
		vm.Reads.Missing = vm.addMissing(vm.Reads.Missing, receiver, key)
	case vm.Restartable:
		vm.ReadRequest = vm.addMissing(vm.ReadRequest, receiver, key)
	default:
		vm.Reads.noteFault(key)
	}
	return value.Undef()
}

// SymbolAccessor reports whether key is "description" and id inherits it from
// Symbol.prototype without an intervening own property shadowing it.
func (vm *VM) SymbolAccessor(id value.Id, key object.Atom) bool {
	if key != vm.Names.Description {
		return false
	}

	// Walk the prototype chain until Symbol.prototype or a shadowing own property.
	cur := id
	for cur != NoObject && int(cur) < len(vm.Heap) {
		if cur == vm.Realm.SymbolProto {
			return true
		}
		if _, own := vm.Heap[cur].Props.Find(key); own {
			return false
		}
		p := vm.Heap[cur].Proto
		if p == nil {
			return false
		}
		cur = *p
	}
	return false
}

// CompanionValue reads the built-in accessor key for receiver, or returns
// Uninit when the accessor does not serve it.
func (vm *VM) CompanionValue(receiver value.Value, key object.Atom) value.Value {
	// A symbol serves only its description; anything else must be a heap object
	// that may be a built-in size accessor or an exotic property.
	if receiver.Kind == value.KindSym {
		if key == vm.Names.Description {
			return vm.AllocStr(vm.Strings.Text(value.StrId(receiver.Sym)))
		}
		return value.Uninit()
	}
	id, ok := receiver.AsObj()
	if !ok || int(id) >= len(vm.Heap) {
		return value.Uninit()
	}
	if key == vm.Names.Size {
		switch k := vm.Heap[id].Kind.(type) {
		case *object.KindMap:
			if k.Map != nil {
				return value.NumVal(float64(k.Map.Live))
			}
		case *object.KindSet:
			if k.Map != nil {
				return value.NumVal(float64(k.Map.Live))
			}
		}
	}
	if vm.ExoticGet != nil {
		if v, found := vm.ExoticGet(vm, id, key); found {
			return v
		}
	}
	return value.Uninit()
}

// companionError is the TypeError for a built-in accessor on owner refusing
// receiver.
func (vm *VM) companionError(owner value.Id, key object.Atom, receiver value.Value) value.Value {
	what := "object"
	if owner != NoObject && int(owner) < len(vm.Heap) {
		if c, ok := vm.Heap[owner].Props.Get(vm.Names.Constructor); ok {
			if id, isObj := c.AsObj(); isObj {
				what = vm.functionName(id)
			}
		}
	}
	return vm.TypeError(fmt.Sprintf("Method get %s.prototype.%s called on incompatible receiver %s", what, vm.KeyText(key), vm.DescribeValue(receiver)))
}

// UnreachableAccessor is the TypeError for a built-in that met a program
// accessor it cannot call.
func (vm *VM) UnreachableAccessor(key object.Atom) value.Value {
	return vm.TypeError(fmt.Sprintf("A built-in cannot call the getter or setter '%s' here; read the property into a variable first.", vm.KeyText(key)))
}

// CheckedNative fails r if the built-in that gave it met a program accessor
// it could not call.
func (vm *VM) CheckedNative(r Result) Result {
	if f := vm.Reads.takeFault(); f.Ok {
		return ErrResult(vm.UnreachableAccessor(f.Val))
	}
	return r
}

// ---------------------------------------------------------------------------
// Reading ahead
// ---------------------------------------------------------------------------

// WithReads runs a built-in body whose reads may meet program getters. A
// getter not read ahead yet reads as undefined and is recorded; if any were,
// the body's outcome is dropped and the missing getters are returned for the
// caller to run, after which the body runs again from the start. So body
// must be repeatable until it finishes.
func (vm *VM) WithReads(body func(*VM) (value.Value, error)) ReadsOutcome {
	// Open a read round: set aside the outer round's missing reads and run the
	// body one level deeper.
	outer := vm.Reads.Missing
	vm.Reads.Missing = nil
	vm.Reads.Depth++
	v, err := body(vm)
	vm.Reads.Depth--

	// Close the round and restore the outer list; the body's outcome stands only
	// if no getter was missing.
	missing := vm.Reads.Missing
	vm.Reads.Missing = outer
	if len(missing) == 0 {
		return ReadsOutcome{Value: v, Err: err}
	}
	return ReadsOutcome{Value: value.Undef(), Missing: missing}
}

// ReadsPending reports whether a read in the current WithReads round met a
// getter not read yet, so what it gave is only a placeholder.
func (vm *VM) ReadsPending() bool { return len(vm.Reads.Missing) != 0 }

// Prefetch turns getters a WithReads round still needs into the error its
// built-in fails with: for a restartable built-in they join ReadRequest and
// the error is ErrReadAhead; any other fails as one that met the getter.
func (vm *VM) Prefetch(missing []MissingRead) error {
	if vm.Restartable {
		for _, m := range missing {
			vm.ReadRequest = vm.addMissing(vm.ReadRequest, m.Receiver, m.Key)
		}
		return ErrReadAhead
	}
	var key object.Atom
	if len(missing) > 0 {
		key = missing[0].Key
	}
	return throwErr(vm.UnreachableAccessor(key))
}

// Reading is WithReads whose missing getters become the call's error, as
// Prefetch makes it.
func (vm *VM) Reading(body func(*VM) (value.Value, error)) (value.Value, error) {
	out := vm.WithReads(body)
	if !out.Done() {
		return value.Undef(), vm.Prefetch(out.Missing)
	}
	return out.Value, out.Err
}

// ---------------------------------------------------------------------------
// Accessors on chains
// ---------------------------------------------------------------------------

// DefineAccessorHalf defines one half of an accessor, as an object literal's
// get x() {} or set x(v) {} does: an existing accessor keeps its other half,
// and a data property, or no property, becomes an accessor with only this
// half.
func (vm *VM) DefineAccessorHalf(id value.Id, key object.Atom, setter bool, f value.Value, enumerable bool) {
	// Start from the existing accessor's halves, or from two undefined halves, and
	// replace the half being defined.
	a := object.Accessor{Get: value.Undef(), Set: value.Undef()}
	if p, ok := vm.Heap[id].Props.Prop(key); ok && p.Flags&object.FlagAccessor != 0 {
		a = vm.Pair(p.Value())
	}
	if setter {
		a.Set = f
	} else {
		a.Get = f
	}
	pair := vm.NewPair(a.Get, a.Set)
	flags := object.FlagAccessor
	if enumerable {
		flags |= object.FlagEnumerable
	}
	vm.storeProp(id, key, pair, flags)
	vm.Heap[id].Flags |= object.FlagAccessors
}

// storeProp sets id's own property key to v with flags, adding it if absent.
func (vm *VM) storeProp(id value.Id, key object.Atom, v value.Value, flags uint8) {
	props := &vm.Heap[id].Props
	if i, ok := props.Find(key); ok {
		p := &(*props.Items.Own())[i]
		p.SetValue(v)
		p.Flags = flags
		return
	}
	props.PushNew(key, v, flags)
}

// AccessorsOnChain reports whether id or an object on its prototype chain
// ever had a program accessor defined on it.
func (vm *VM) AccessorsOnChain(id value.Id) bool {
	for cur, ok := id, true; ok; cur, ok = vm.protoOf(cur) {
		if vm.Heap[cur].Flags&object.FlagAccessors != 0 {
			return true
		}
	}
	return false
}

// AccessorOnChain returns the halves of the property key found first on id's
// chain, when that property is an accessor.
func (vm *VM) AccessorOnChain(id value.Id, key object.Atom) (object.Accessor, bool) {
	for cur, ok := id, true; ok; cur, ok = vm.protoOf(cur) {
		if p, found := vm.Heap[cur].Props.Prop(key); found {
			if p.Flags&object.FlagAccessor == 0 {
				return object.Accessor{}, false
			}
			return vm.Pair(p.Value()), true
		}
		if vm.HasOwn(cur, key) {
			return object.Accessor{}, false
		}
	}
	return object.Accessor{}, false
}

// HasProgramGetter reports whether the property key found first on id's
// chain is an accessor whose getter is a program function, which GetCalling
// would call.
func (vm *VM) HasProgramGetter(id value.Id, key object.Atom) bool {
	if !vm.AccessorsOnChain(id) {
		return false
	}
	a, ok := vm.AccessorOnChain(id, key)
	return ok && vm.IsProgramHalf(a.Get)
}

// SetterOnly reports whether the property key found first on id's chain is
// an accessor with no getter, which a copy for the host leaves out.
func (vm *VM) SetterOnly(id value.Id, key object.Atom) bool {
	a, ok := vm.AccessorOnChain(id, key)
	return ok && a.Get.Kind == value.KindUndef
}

// AccessorLabel returns how display shows a program accessor in place of its
// value.
func (vm *VM) AccessorLabel(pairVal value.Value) string {
	a := vm.Pair(pairVal)
	switch {
	case a.Get.Kind == value.KindUndef:
		return LabelSetter
	case a.Set.Kind == value.KindUndef:
		return LabelGetter
	}
	return LabelGetterSetter
}

// Peek is [[Get]] of key on id for display and diagnostics, which never run
// program code: a program getter reads as undefined.
func (vm *VM) Peek(id value.Id, key object.Atom) value.Value {
	// Read with program code held off, and drop any getter the read reached so it
	// shows as undefined.
	outer := vm.OpAccess
	vm.OpAccess = true
	v := vm.GetObj(id, key)
	vm.OpAccess = outer
	vm.RestrictedHit = false
	if vm.takeGetterHit().Ok {
		return value.Undef()
	}
	return v
}

// takeGetterHit clears GetterHit and returns the getter it held, if any.
func (vm *VM) takeGetterHit() Optional[value.Value] {
	g := vm.GetterHit
	vm.GetterHit = value.Undef()
	if g.Kind == value.KindUndef {
		return Optional[value.Value]{}
	}
	return Some(g)
}

// takeSetterHit clears SetterHit and returns the setter it held, if any.
func (vm *VM) takeSetterHit() Optional[value.Value] {
	s := vm.SetterHit
	vm.SetterHit = value.Undef()
	if s.Kind == value.KindUndef {
		return Optional[value.Value]{}
	}
	return Some(s)
}

// ShownEntries returns id's own enumerable string-keyed properties for
// display, which runs no program code: a program accessor shows as its label.
func (vm *VM) ShownEntries(id value.Id) []ShownEntry {
	// Without program accessors on the object, the plain own entries are the
	// display entries; otherwise each key is checked for a program accessor.
	if vm.Heap[id].Flags&object.FlagAccessors == 0 {
		entries := vm.OwnEntries(id)
		out := make([]ShownEntry, len(entries))
		for i, e := range entries {
			out[i] = ShownEntry{Key: e.Key, Value: e.Value}
		}
		return out
	}
	keys := vm.OwnKeys(id)
	out := make([]ShownEntry, 0, len(keys))
	for _, k := range keys {
		if p, ok := vm.Heap[id].Props.Prop(k); ok && p.Flags&object.FlagAccessor != 0 && vm.IsProgramAccessor(p.Value()) {
			out = append(out, ShownEntry{Key: k, Value: value.Undef(), Label: vm.AccessorLabel(p.Value())})
			continue
		}
		out = append(out, ShownEntry{Key: k, Value: vm.Peek(id, k)})
	}
	return out
}

// ShownProperty returns a property, own or inherited, as display shows it: a
// program accessor gives its label and ok false, anything else its value.
func (vm *VM) ShownProperty(id value.Id, key object.Atom) (v value.Value, label string, ok bool) {
	for cur, more := id, true; more; cur, more = vm.protoOf(cur) {
		if p, found := vm.Heap[cur].Props.Prop(key); found {
			if p.Flags&object.FlagAccessor != 0 && vm.IsProgramAccessor(p.Value()) {
				return value.Undef(), vm.AccessorLabel(p.Value()), false
			}
			break
		}
		if vm.HasOwn(cur, key) {
			break
		}
	}
	return vm.Peek(id, key), "", true
}

// ---------------------------------------------------------------------------
// Reads and writes that call program accessors
// ---------------------------------------------------------------------------

// GetStepping is [[Get]] of key on id for a native frame's step: a program
// getter met is not called here, but pushed as a call for the step to return,
// so it runs from a frame of its own.
func (vm *VM) GetStepping(id value.Id, key object.Atom) (Got, error) {
	// Read with the getter call held off, so a program getter is returned as a
	// call to make rather than run.
	outer := vm.OpAccess
	vm.OpAccess = true
	v := vm.GetObj(id, key)
	vm.OpAccess = outer
	return vm.got(v, value.ObjVal(id)), nil
}

// GetSteppingValue is GetStepping for any value, read as Get reads it.
func (vm *VM) GetSteppingValue(v value.Value, key object.Atom) (Got, error) {
	// Read through the generic Get, which may throw; a throw is the step's error
	// and any getter hit with it is dropped.
	outer := vm.OpAccess
	vm.OpAccess = true
	r := vm.Get(v, key)
	vm.OpAccess = outer
	if r.Threw {
		vm.takeGetterHit()
		return Got{}, throwErr(r.Value)
	}
	return vm.got(r.Value, v), nil
}

// got turns a stepping read into its value, or the call of its getter.
func (vm *VM) got(v, receiver value.Value) Got {
	if g := vm.takeGetterHit(); g.Ok {
		vm.push(g.Val)
		vm.push(receiver)
		return Got{Value: value.Undef(), Call: true, Step: CallStep(0)}
	}
	return Got{Value: v}
}

// GetCalling is [[Get]] of key on id calling a program getter here, inline,
// to completion.
func (vm *VM) GetCalling(id value.Id, key object.Atom) Result {
	// Read with the getter call held off, then run a program getter, if the read
	// met one, to completion with the object as this.
	outer := vm.OpAccess
	vm.OpAccess = true
	v := vm.GetObj(id, key)
	vm.OpAccess = false
	r := OkResult(v)
	if g := vm.takeGetterHit(); g.Ok {
		r = vm.CallWithThis(g.Val, value.ObjVal(id), nil)
	}
	vm.OpAccess = outer
	return r
}

// GetCallingValue is GetCalling for any value, read as Get reads it.
func (vm *VM) GetCallingValue(v value.Value, key object.Atom) Result {
	// Read through the generic Get, then run a program getter, if it met one and
	// the read did not throw, to completion with the value as this.
	outer := vm.OpAccess
	vm.OpAccess = true
	r := vm.Get(v, key)
	vm.OpAccess = false
	if g := vm.takeGetterHit(); g.Ok && !r.Threw {
		r = vm.CallWithThis(g.Val, v, nil)
	}
	vm.OpAccess = outer
	return r
}

// readOf turns an instruction's read into a Read.
func (vm *VM) readOf(r Result) (Read, error) {
	g := vm.takeGetterHit()
	if r.Threw {
		return Read{}, throwErr(r.Value)
	}
	if g.Ok {
		return Read{Value: value.Undef(), Getter: g.Val, IsGetter: true}, nil
	}
	return Read{Value: r.Value}, nil
}

// OpRead is an instruction's read of key on o: its value, or the program
// getter to call.
func (vm *VM) OpRead(o value.Value, key object.Atom) (Read, error) {
	vm.OpAccess = true
	r := vm.Get(o, key)
	vm.OpAccess = false
	return vm.readOf(r)
}

// OpReadElem is OpRead with a computed key.
func (vm *VM) OpReadElem(o, k value.Value) (Read, error) {
	vm.OpAccess = true
	r := vm.GetElem(o, k)
	vm.OpAccess = false
	return vm.readOf(r)
}

// writeOf finishes an instruction's write: the program setter it met, if any.
func (vm *VM) writeOf(err error) (Optional[value.Value], error) {
	s := vm.takeSetterHit()
	if err != nil {
		return Optional[value.Value]{}, err
	}
	return s, nil
}

// OpWrite is an instruction's write of v to key on o: the program setter it
// met and must call, if any.
func (vm *VM) OpWrite(o value.Value, key object.Atom, v value.Value) (Optional[value.Value], error) {
	vm.OpAccess = true
	err := vm.Set(o, key, v)
	vm.OpAccess = false
	return vm.writeOf(err)
}

// OpWriteComputed is OpWrite whose computed says whether the key came from a
// bracket expression.
func (vm *VM) OpWriteComputed(o value.Value, key object.Atom, v value.Value, computed bool) (Optional[value.Value], error) {
	vm.OpAccess = true
	err := vm.SetComputed(o, key, v, computed)
	vm.OpAccess = false
	return vm.writeOf(err)
}

// OpWriteElem is OpWrite with a computed key.
func (vm *VM) OpWriteElem(o, k, v value.Value) (Optional[value.Value], error) {
	vm.OpAccess = true
	err := vm.SetElem(o, k, v)
	vm.OpAccess = false
	return vm.writeOf(err)
}

// EnterGetter calls the program getter g with receiver.
func (vm *VM) EnterGetter(g, receiver value.Value) Result {
	return vm.CallWithThis(g, receiver, nil)
}

// EnterGetterMethod calls the program getter g an instruction's method read
// met on receiver, leaving the method it gives beneath the receiver on the
// stack, ready for the call that follows.
func (vm *VM) EnterGetterMethod(g, receiver value.Value) error {
	vm.push(receiver)
	return vm.EnterNativeWith(NativeOpCallbacks, SubGetterMethod, value.Undef(), value.Undef(), []value.Value{g, receiver}).Err()
}

// EnterSetter calls the program setter s an instruction's write met, with
// receiver and v; the write gives v, which is left on the stack.
func (vm *VM) EnterSetter(s, receiver, v value.Value) error {
	return vm.EnterNativeWith(NativeOpCallbacks, SubSetter, value.Undef(), value.Undef(), []value.Value{s, receiver, v}).Err()
}

// EnterSetterDrop is EnterSetter for a write whose result is discarded.
func (vm *VM) EnterSetterDrop(s, receiver, v value.Value) error {
	return vm.EnterNativeWith(NativeOpCallbacks, SubSetterDrop, value.Undef(), value.Undef(), []value.Value{s, receiver, v}).Err()
}

// CopyByFrame copies the sources' own enumerable properties to target by a
// copy frame (see CopyStep) in the given mode, leaving excluded keys out.
func (vm *VM) CopyByFrame(mode int, target value.Value, sources []value.Value, excluded []object.Atom) Result {
	// Gather the sources into an array and the excluded keys into another, then
	// start the copy frame with its slots at their initial values.
	list := value.ObjVal(vm.NewArray(sources))
	skip := value.Undef()
	if len(excluded) > 0 {
		keys := make([]value.Value, len(excluded))
		for i, k := range excluded {
			keys[i] = vm.AtomVal(k)
		}
		skip = value.ObjVal(vm.NewArray(keys))
	}
	slots := []value.Value{
		copySlotMode:     value.NumVal(float64(mode)),
		copySlotTarget:   target,
		copySlotSources:  list,
		copySlotSourceI:  value.NumVal(0),
		copySlotKeys:     value.Undef(),
		copySlotKeyI:     value.NumVal(0),
		copySlotExcluded: skip,
		copySlotCalling:  value.NumVal(copyCallNone),
	}
	return vm.EnterNativeWith(NativeOpCallbacks, SubCopy, value.Undef(), value.Undef(), slots)
}

// ---------------------------------------------------------------------------
// Own properties and descriptors
// ---------------------------------------------------------------------------

// elementAttrs returns the writable, enumerable, and configurable attributes
// an array's elements share, which sealing and freezing narrow.
func (vm *VM) elementAttrs(id value.Id) (writable, enumerable, configurable bool) {
	flags := vm.Heap[id].Flags
	return flags&object.FlagFrozen == 0, true, flags&(object.FlagFrozen|object.FlagSealed) == 0
}

// OwnSlotOf describes id's own property key, as getOwnPropertyDescriptor and
// defineProperty see it: an array's live elements and length, an arguments
// object's elements, a function's name and length, a built-in accessor (whose
// halves become its companions from then on), or an ordinary property.
func (vm *VM) OwnSlotOf(id value.Id, key object.Atom) (OwnSlot, bool) {
	// Take the object's flags and the key's index form, then answer from its
	// kind's own exotic slots, if it has one for key.
	o := &vm.Heap[id]
	flags := o.Flags
	fixedAll := flags&(object.FlagFrozen|object.FlagSealed) != 0
	frozen := flags&object.FlagFrozen != 0
	index, isIndex := vm.Strings.Index(key)
	switch k := o.Kind.(type) {
	case *object.KindArray:
		w, e, c := vm.elementAttrs(id)
		if isIndex {
			if int(index) < len(k.Items) {
				v := k.Items[index]
				if v.Kind == value.KindUninit {
					return OwnSlot{}, false
				}
				return OwnSlot{Value: v, Writable: w, Enumerable: e, Configurable: c}, true
			}
			if flags&object.FlagSparse == 0 {
				return OwnSlot{}, false
			}
		} else if key == vm.Names.Length {
			return OwnSlot{Value: value.NumVal(float64(vm.ArrayLen(id))), Writable: w}, true
		}
	case *object.KindArguments:
		if isIndex && int(index) < len(k.Items) && k.Items[index].Kind != value.KindUninit {
			return OwnSlot{Value: k.Items[index], Writable: !frozen, Enumerable: true, Configurable: !fixedAll}, true
		}
	case *object.KindClosure, *object.KindNative:
		if vm.builtinFunctionKey(id, key) {
			return OwnSlot{Value: vm.GetObj(id, key), Configurable: !fixedAll}, true
		}
	case *object.KindBytes:
		if vm.BytesIndexLen != nil && isIndex && int(index) < vm.BytesIndexLen(vm, id) {
			return OwnSlot{Value: vm.GetObj(id, key), Writable: true, Enumerable: true, Configurable: true}, true
		}
	}

	// Find the ordinary property, settle a pending stack property, and turn a
	// built-in accessor into its companions the first time it is described.
	i, ok := o.Props.Find(key)
	if !ok {
		return OwnSlot{}, false
	}
	if o.Props.Items.Slice()[i].Flags&object.FlagPendingStack != 0 {
		vm.fixStack(id, key)
	}
	p := vm.Heap[id].Props.Items.Slice()[i]
	if p.Value().Kind == value.KindUninit {
		// A built-in accessor: from now on its halves are its companions.
		get, set := vm.NewCompanions(key)
		pair := vm.NewPair(get, set)
		own := &(*vm.Heap[id].Props.Items.Own())[i]
		own.SetValue(pair)
		own.Flags = object.FlagAccessor
		return OwnSlot{Accessor: true, Get: get, Set: set, Configurable: !fixedAll}, true
	}

	// Describe the ordinary property: an accessor gives its halves, a data
	// property its value and attributes.
	slot := OwnSlot{
		Enumerable:   p.Flags&object.FlagEnumerable != 0,
		Configurable: p.Flags&object.FlagFixed == 0 && !fixedAll,
	}
	if p.Flags&object.FlagAccessor != 0 {
		a := vm.Pair(p.Value())
		slot.Accessor, slot.Get, slot.Set = true, a.Get, a.Set
		return slot, true
	}
	slot.Value = p.Value()
	slot.Writable = p.Flags&object.FlagWritable != 0 && !frozen
	return slot, true
}

// OwnPropertyKeys returns every own key of id: element indices, an array's
// length, then integer keys ascending (before a function's length and name),
// other string keys in insertion order, and symbol keys.
func (vm *VM) OwnPropertyKeys(id value.Id) []object.Atom {
	// A namespace's names come from the host and it has no other own keys.
	o := &vm.Heap[id]
	if _, isNS := o.Kind.(*object.KindNamespace); isNS {
		if vm.NamespaceNames != nil {
			return vm.NamespaceNames(vm, id)
		}
		return nil
	}

	// Collect the element indices of an array, arguments object, or bytes view,
	// skipping holes.
	var out, leading []object.Atom
	var leadsLength, leadsName bool
	_, isArray := o.Kind.(*object.KindArray)
	isFn := vm.isFunction(id)
	var items []value.Value
	switch k := o.Kind.(type) {
	case *object.KindArray:
		items = k.Items
	case *object.KindArguments:
		items = k.Items
	case *object.KindBytes:
		if vm.BytesIndexLen != nil {
			n := vm.BytesIndexLen(vm, id)
			for i := range n {
				out = append(out, vm.Strings.Intern(strconv.Itoa(i)))
			}
		}
	}
	for i, v := range items {
		if v.Kind != value.KindUninit {
			out = append(out, vm.Strings.Intern(strconv.Itoa(i)))
		}
	}

	// A function's length and name lead the string keys unless they were deleted.
	if isFn {
		if _, own := o.Props.Find(vm.Names.Length); own || o.Flags&object.FlagLengthDeleted == 0 {
			leading = append(leading, vm.Names.Length)
			leadsLength = true
		}
		if _, own := o.Props.Find(vm.Names.Name); own || o.Flags&object.FlagNameDeleted == 0 {
			leading = append(leading, vm.Names.Name)
			leadsName = true
		}
	}

	// Sort the ordinary properties into integer keys, other string keys, and
	// symbols, leaving out the leading keys already placed.
	type indexed struct {
		i   uint32
		key object.Atom
	}
	var ints []indexed
	var strs, syms []object.Atom
	for _, p := range o.Props.Items.Slice() {
		switch {
		case leadsLength && p.Key == vm.Names.Length, leadsName && p.Key == vm.Names.Name:
		case IsSymbolAtom(p.Key):
			syms = append(syms, p.Key)
		default:
			if i, ok := vm.Strings.Index(p.Key); ok {
				ints = append(ints, indexed{i, p.Key})
			} else if !(isArray && p.Key == vm.Names.Length) {
				strs = append(strs, p.Key)
			}
		}
	}

	// Append remaining keys in spec order: sorted indices, length, leading, strings, symbols.
	slices.SortFunc(ints, func(a, b indexed) int { return cmp.Compare(a.i, b.i) })
	for _, e := range ints {
		out = append(out, e.key)
	}
	if isArray {
		out = append(out, vm.Names.Length)
	}
	out = append(out, leading...)
	out = append(out, strs...)
	return append(out, syms...)
}

// ToPropertyDescriptor converts a program's descriptor object, reading each
// field through its chain in the order the language reads them.
func (vm *VM) ToPropertyDescriptor(v value.Value) (Descriptor, error) {
	// An object that is not a namespace is required; then read each descriptor
	// field in the language's order, so reads with side effects happen in that
	// order.
	id, ok := v.AsObj()
	if !ok || vm.IsNamespace(id) {
		return Descriptor{}, vm.typeErr("Property description must be an object: %s", vm.DescribeValue(v))
	}
	var d Descriptor
	fields := []object.Atom{
		vm.Names.Enumerable, vm.Names.Configurable, vm.Names.Value,
		vm.Names.Writable, vm.Names.Get, vm.Names.Set,
	}
	for _, key := range fields {
		if !vm.HasKey(id, key) {
			continue
		}
		x := vm.GetObj(id, key)
		if x.Kind == value.KindUninit {
			r := vm.Get(v, key)
			if r.Threw {
				return Descriptor{}, throwErr(r.Value)
			}
			x = r.Value
		}
		switch key {
		case vm.Names.Enumerable:
			b := vm.ToBool(x)
			d.Enumerable = &b
		case vm.Names.Configurable:
			b := vm.ToBool(x)
			d.Configurable = &b
		case vm.Names.Value:
			d.Value = &x
		case vm.Names.Writable:
			b := vm.ToBool(x)
			d.Writable = &b
		default:
			callable := vm.IsCallable(x) && !vm.IsNamespace(x.Obj)
			if x.Kind != value.KindUndef && !callable {
				what := "Setter"
				if key == vm.Names.Get {
					what = "Getter"
				}
				return Descriptor{}, vm.typeErr("%s must be a function: %s", what, vm.DescribeValue(x))
			}
			if key == vm.Names.Get {
				d.Get = &x
			} else {
				d.Set = &x
			}
		}
	}
	if d.IsAccessor() && d.IsData() {
		return Descriptor{}, throwErr(vm.TypeError(descriptorBothMessage))
	}
	return d, nil
}

// GetOwnPropertyDescriptor returns the descriptor object of id's own property
// key, as Object.getOwnPropertyDescriptor gives it, or undefined.
func (vm *VM) GetOwnPropertyDescriptor(id value.Id, key object.Atom) value.Value {
	slot, ok := vm.OwnSlotOf(id, key)
	return vm.DescriptorObject(slot, ok)
}

// DescriptorObject is FromPropertyDescriptor: an object holding slot's fields,
// or undefined when ok is false.
func (vm *VM) DescriptorObject(slot OwnSlot, ok bool) value.Value {
	// An absent property gives undefined; otherwise build the object with the
	// accessor or data fields and then the shared attributes.
	if !ok {
		return value.Undef()
	}
	id := vm.NewObject()
	if slot.Accessor {
		vm.Define(id, vm.Names.Get, slot.Get)
		vm.Define(id, vm.Names.Set, slot.Set)
	} else {
		vm.Define(id, vm.Names.Value, slot.Value)
		vm.Define(id, vm.Names.Writable, value.BoolVal(slot.Writable))
	}
	vm.Define(id, vm.Names.Enumerable, value.BoolVal(slot.Enumerable))
	vm.Define(id, vm.Names.Configurable, value.BoolVal(slot.Configurable))
	return value.ObjVal(id)
}

// DefineProperty is DefinePropertyOrThrow: it defines id's own property key
// as desc describes, or fails with a TypeError.
func (vm *VM) DefineProperty(id value.Id, key object.Atom, desc Descriptor) error {
	// For an object value, refuse a circular result first; then define the
	// property and explain the refusal.
	if desc.Value != nil && desc.Value.Kind == value.KindObj {
		label := "Object assignment result"
		if _, isArray := vm.Heap[id].Kind.(*object.KindArray); isArray {
			label = "Array assignment result"
		}
		if err := vm.RejectCircular(id, *desc.Value, label); err != nil {
			return err
		}
	}
	ok, err := vm.DefineOwnProperty(id, key, desc)
	if err != nil || ok {
		return err
	}
	if vm.Heap[id].Flags&object.FlagNonExtensible != 0 {
		if _, exists := vm.OwnSlotOf(id, key); !exists {
			return vm.typeErr("Cannot define property %s, object is not extensible", vm.KeyText(key))
		}
	}
	return vm.typeErr("Cannot redefine property: %s", vm.KeyText(key))
}

// DefineOwnProperty is ValidateAndApplyPropertyDescriptor for an own
// property: false where the language answers false, and a TypeError for what
// the object model cannot hold (an accessor on an array element, or elements
// whose attributes differ from their array's shared ones). Everything is
// checked before anything changes.
func (vm *VM) DefineOwnProperty(id value.Id, key object.Atom, desc Descriptor) (bool, error) {
	// Refuse when the property cannot be added or changed, then dispatch an
	// element or length definition to its exotic handler.
	current, exists := vm.OwnSlotOf(id, key)
	if !exists && vm.Heap[id].Flags&object.FlagNonExtensible != 0 {
		return false, nil
	}
	if exists && !vm.compatible(current, desc) {
		return false, nil
	}

	// Dispatch exotic index/length definitions before falling back to ordinary slots.
	var cur *OwnSlot
	if exists {
		cur = &current
	}
	index, isIndex := vm.Strings.Index(key)
	switch k := vm.Heap[id].Kind.(type) {
	case *object.KindArray:
		if isIndex {
			return vm.defineElement(id, index, cur, desc)
		}
		if key == vm.Names.Length && vm.Heap[id].Flags&object.FlagSparse == 0 {
			return vm.defineLength(id, desc)
		}
	case *object.KindBytes:
		if isIndex {
			return vm.defineByte(id, index, key, desc)
		}
	case *object.KindArguments:
		if isIndex && int(index) < len(k.Items) && k.Items[index].Kind != value.KindUninit {
			// An argument with other attributes, or made an accessor, becomes
			// an ordinary property.
			slot := vm.applied(cur, desc)
			if !slot.Accessor && slot.attrs() == allDataAttrs {
				k.Items[index] = slot.Value
				vm.markContained(slot.Value)
				return true, nil
			}
			k.Items[index] = value.Uninit()
			vm.writeSlot(id, key, slot)
			return true, nil
		}
	}
	vm.writeSlot(id, key, vm.applied(cur, desc))
	return true, nil
}

// compatible reports whether desc may change current; a configurable current
// may change in any way.
func (vm *VM) compatible(current OwnSlot, desc Descriptor) bool {
	// A configurable property may change freely; otherwise forbid making it
	// configurable or changing its enumerability, then check what a fixed property
	// still allows.
	switch {
	case current.Configurable:
		return true
	case boolOr(desc.Configurable, false):
		return false
	case desc.Enumerable != nil && *desc.Enumerable != current.Enumerable:
		return false
	}
	if current.Accessor {
		if desc.IsData() {
			return false
		}
		return (desc.Get == nil || vm.StrictEq(*desc.Get, current.Get)) &&
			(desc.Set == nil || vm.StrictEq(*desc.Set, current.Set))
	}
	if desc.IsAccessor() {
		return false
	}
	if current.Writable {
		return true
	}
	return !boolOr(desc.Writable, false) && (desc.Value == nil || vm.SameValue(*desc.Value, current.Value))
}

// created is the property desc makes from nothing, with the given attributes;
// a field desc leaves out is false or undefined.
func created(desc Descriptor, enumerable, configurable bool) OwnSlot {
	if desc.IsAccessor() {
		return OwnSlot{
			Accessor:     true,
			Get:          valueOr(desc.Get, value.Undef()),
			Set:          valueOr(desc.Set, value.Undef()),
			Enumerable:   enumerable,
			Configurable: configurable,
		}
	}
	return OwnSlot{
		Value:        valueOr(desc.Value, value.Undef()),
		Writable:     boolOr(desc.Writable, false),
		Enumerable:   enumerable,
		Configurable: configurable,
	}
}

// applied is the property desc makes: a new one, or current with desc's
// fields applied, where a change of kind keeps only the attributes.
func (vm *VM) applied(current *OwnSlot, desc Descriptor) OwnSlot {
	// A property made from nothing starts from desc alone; otherwise merge desc
	// into current, starting over when the kind changes.
	if current == nil {
		return created(desc, boolOr(desc.Enumerable, false), boolOr(desc.Configurable, false))
	}
	enumerable := boolOr(desc.Enumerable, current.Enumerable)
	configurable := boolOr(desc.Configurable, current.Configurable)
	switch {
	case !current.Accessor && desc.IsAccessor(), current.Accessor && desc.IsData():
		return created(desc, enumerable, configurable)
	case current.Accessor:
		return OwnSlot{
			Accessor:     true,
			Get:          valueOr(desc.Get, current.Get),
			Set:          valueOr(desc.Set, current.Set),
			Enumerable:   enumerable,
			Configurable: configurable,
		}
	}
	return OwnSlot{
		Value:        valueOr(desc.Value, current.Value),
		Writable:     boolOr(desc.Writable, current.Writable),
		Enumerable:   enumerable,
		Configurable: configurable,
	}
}

// writeSlot stores slot as id's ordinary own property key.
func (vm *VM) writeSlot(id value.Id, key object.Atom, slot OwnSlot) {
	// Translate the slot's attributes to flags, then keep the accessor pair or the
	// data value and store it.
	var flags uint8
	if slot.Enumerable {
		flags |= object.FlagEnumerable
	}
	if !slot.Configurable {
		flags |= object.FlagFixed
	}
	v := slot.Value
	if slot.Accessor {
		flags |= object.FlagAccessor
		if vm.IsProgramHalf(slot.Get) || vm.IsProgramHalf(slot.Set) {
			vm.Heap[id].Flags |= object.FlagAccessors
		}
		v = vm.NewPair(slot.Get, slot.Set)
	} else {
		if slot.Writable {
			flags |= object.FlagWritable
		}
		vm.markContained(v)
	}
	vm.storeProp(id, key, v, flags)
}

// defineElement defines an array element: elements have no slots of their
// own, so only data with the array's shared attributes fits.
func (vm *VM) defineElement(id value.Id, i uint32, current *OwnSlot, desc Descriptor) (bool, error) {
	// Reject an accessor element, take the element's current attributes as
	// defaults, require them to equal the array's shared ones, then store a given
	// value.
	if desc.IsAccessor() {
		return false, throwErr(vm.TypeError(elementAccessorMessage))
	}
	var bw, be, bc bool
	if current != nil {
		bw, be, bc = current.Writable, current.Enumerable, current.Configurable
	}
	w, e, c := vm.elementAttrs(id)
	if boolOr(desc.Writable, bw) != w || boolOr(desc.Enumerable, be) != e || boolOr(desc.Configurable, bc) != c {
		return false, throwErr(vm.TypeError(elementAttributesMessage))
	}
	if current == nil || desc.Value != nil {
		vm.Define(id, vm.Strings.Intern(strconv.Itoa(int(i))), valueOr(desc.Value, value.Undef()))
	}
	return true, nil
}

// defineByte defines an indexed element on a KindBytes view.
func (vm *VM) defineByte(id value.Id, i uint32, key object.Atom, desc Descriptor) (bool, error) {
	// Reject an accessor, refuse an index past the view, require the attributes a
	// bytes element always has, then write a given value.
	if desc.IsAccessor() {
		return false, throwErr(vm.TypeError(elementAccessorMessage))
	}
	if vm.BytesIndexLen == nil || int(i) >= vm.BytesIndexLen(vm, id) {
		return false, nil
	}
	if !boolOr(desc.Writable, true) || !boolOr(desc.Enumerable, true) || !boolOr(desc.Configurable, true) {
		return false, throwErr(vm.TypeError(elementAttributesMessage))
	}
	if desc.Value != nil {
		n, err := vm.lengthNumber(*desc.Value)
		if err != nil {
			return false, err
		}
		if err := vm.SetObj(id, key, value.NumVal(n)); err != nil {
			return false, err
		}
	}
	return true, nil
}

// defineLength defines an array's length: its value, or making it read-only,
// which the shared element attributes cannot hold apart from freezing.
func (vm *VM) defineLength(id value.Id, desc Descriptor) (bool, error) {
	// Refuse what a fixed length cannot do, then apply a given value: unchanged is
	// fine, a frozen array refuses, anything else resizes the array.
	if desc.IsAccessor() || boolOr(desc.Configurable, false) || boolOr(desc.Enumerable, false) {
		return false, nil
	}
	if writable, _, _ := vm.elementAttrs(id); desc.Writable != nil && !*desc.Writable && writable {
		return false, throwErr(vm.TypeError(readOnlyLengthMessage))
	}
	if desc.Value == nil {
		return true, nil
	}
	n, err := vm.lengthNumber(*desc.Value)
	if err != nil {
		return false, err
	}
	if n == float64(vm.ArrayLen(id)) {
		return true, nil
	}
	if vm.Heap[id].Flags&object.FlagFrozen != 0 {
		return false, nil
	}
	return true, vm.SetObj(id, vm.Names.Length, value.NumVal(n))
}

// lengthNumber converts a length a descriptor gives to a number.
func (vm *VM) lengthNumber(v value.Value) (float64, error) {
	switch v.Kind {
	case value.KindNum:
		return v.Num, nil
	case value.KindBool:
		if v.Bool {
			return 1, nil
		}
		return 0, nil
	case value.KindNull:
		return 0, nil
	case value.KindStr:
		return value.StrToNum(vm.Text(v.Str)), nil
	case value.KindObj:
		s, err := vm.ToString(v)
		if err != nil {
			return 0, err
		}
		return value.StrToNum(s), nil
	case value.KindSym, value.KindBig:
		return 0, vm.typeErr("Cannot convert %s to a number", vm.DescribeValue(v))
	}
	return math.NaN(), nil
}

// ---------------------------------------------------------------------------
// Accessor frames
// ---------------------------------------------------------------------------

// GetterMethodStep calls the getter in slot 0 on the receiver in slot 1 for
// a method read. The method it gives replaces the stack slot beneath the
// frame's callee, and the frame's value is the receiver, so the method and
// its receiver are left ready for the call that follows.
func GetterMethodStep(vm *VM, fr Frame, in Input) (NativeStep, error) {
	switch in.Kind {
	case InputStart:
		return fr.CallSlots(vm, fr.Get(vm, 0), fr.Get(vm, 1))
	case InputReturned:
		if under := fr.base - getterMethodBelow; under >= 0 {
			vm.Stack[under] = value.Pack(in.Value)
		}
		return DoneStep(fr.Get(vm, 1)), nil
	case InputThrew:
		return NativeStep{}, throwErr(in.Value)
	}
	return DoneStep(value.Undef()), nil
}

// getterMethodBelow is how far below a getter-method frame's first slot the
// method goes: beneath its this and callee.
const getterMethodBelow = 3

// SetterStep calls the setter in slot 0 on the receiver in slot 1 with the
// value in slot 2, and gives that value.
func SetterStep(vm *VM, fr Frame, in Input) (NativeStep, error) {
	switch in.Kind {
	case InputStart:
		return fr.CallSlots(vm, fr.Get(vm, 0), fr.Get(vm, 1), fr.Get(vm, 2))
	case InputReturned:
		return DoneStep(fr.Get(vm, 2)), nil
	case InputThrew:
		return NativeStep{}, throwErr(in.Value)
	}
	return DoneStep(value.Undef()), nil
}

// SetterDropStep is SetterStep leaving no value.
func SetterDropStep(vm *VM, fr Frame, in Input) (NativeStep, error) {
	switch in.Kind {
	case InputStart:
		return fr.CallSlots(vm, fr.Get(vm, 0), fr.Get(vm, 1), fr.Get(vm, 2))
	case InputThrew:
		return NativeStep{}, throwErr(in.Value)
	}
	return DoneEmptyStep(), nil
}

// CopyStep copies the own enumerable properties of each source in the array
// in its sources slot to its target, as Object.assign, object spread and
// rest, Object.entries, and Object.values do, key by key. Each program getter
// it meets, and for Object.assign each program setter on the target's chain,
// is called from a frame of its own, so it may wait and be suspended.
func CopyStep(vm *VM, fr Frame, in Input) (NativeStep, error) {
	// Take the pending call kind out of the frame and handle the input; a throw
	// ends the copy and a getter's return is stored as the key's value.
	calling := fr.Index(vm, copySlotCalling)
	fr.SetIndex(vm, copySlotCalling, copyCallNone)
	switch in.Kind {
	case InputThrew:
		return NativeStep{}, throwErr(in.Value)
	case InputFinished:
		return DoneEmptyStep(), nil
	case InputReturned:
		if calling == copyCallGetter {
			if step, ok, err := vm.copyValue(fr, in.Value); err != nil || ok {
				return step, err
			}
		}
	}
	mode := fr.Index(vm, copySlotMode)
	for {
		i := fr.Index(vm, copySlotSourceI)
		src, more := vm.listItem(fr.Get(vm, copySlotSources), i)
		if !more {
			if mode == CopySpread {
				return DoneEmptyStep(), nil
			}
			return DoneStep(fr.Get(vm, copySlotTarget)), nil
		}
		s, isObj := src.AsObj()
		if !isObj {
			// Object.assign copies a string's indices, which calls nothing.
			if t, ok := fr.Get(vm, copySlotTarget).AsObj(); ok && mode == CopyAssign && src.Kind == value.KindStr {
				vm.copyStringIndices(t, src)
			}
			vm.copyNextSource(fr, i)
			continue
		}
		if fr.Get(vm, copySlotKeys).Kind == value.KindUndef {
			keys := vm.OwnPropertyKeys(s)
			vals := make([]value.Value, len(keys))
			for j, k := range keys {
				vals[j] = vm.AtomVal(k)
			}
			fr.Set(vm, copySlotKeys, value.ObjVal(vm.NewArray(vals)))
			fr.SetIndex(vm, copySlotKeyI, 0)
		}
		ki := fr.Index(vm, copySlotKeyI)
		kv, hasKey := vm.listItem(fr.Get(vm, copySlotKeys), ki)
		if !hasKey {
			vm.copyNextSource(fr, i)
			continue
		}
		fr.SetIndex(vm, copySlotKeyI, ki+1)
		k, err := vm.ToPropertyKey(kv)
		if err != nil {
			return NativeStep{}, err
		}
		// Strings, or strings and the iterator symbols.
		stringsOnly := mode == CopyEntries || mode == CopyValues
		if IsSymbolAtom(k) && (stringsOnly || k > object.SymAsyncIterator) {
			continue
		}
		if vm.copyExcluded(fr, k) {
			continue
		}
		if slot, ok := vm.OwnSlotOf(s, k); !ok || !slot.Enumerable {
			continue
		}
		got, err := vm.GetStepping(s, k)
		if err != nil {
			return NativeStep{}, err
		}
		if got.Call {
			fr.SetIndex(vm, copySlotCalling, copyCallGetter)
			return got.Step, nil
		}
		if step, ok, err := vm.copyValue(fr, got.Value); err != nil || ok {
			return step, err
		}
	}
}

// copyValue stores v, the value of the key just read, as the copy's mode
// does. For Object.assign meeting a program setter it returns that call as
// the step to make, with ok set.
func (vm *VM) copyValue(fr Frame, v value.Value) (step NativeStep, ok bool, err error) {
	// Read the key just copied and the target; then store the value as the mode
	// does: entries and values append, assign sets, and the rest define.
	kv, _ := vm.listItem(fr.Get(vm, copySlotKeys), fr.Index(vm, copySlotKeyI)-1)
	k, err := vm.ToPropertyKey(kv)
	if err != nil {
		return NativeStep{}, false, err
	}
	target := fr.Get(vm, copySlotTarget)
	t, isObj := target.AsObj()
	if !isObj {
		return NativeStep{}, false, nil
	}
	switch fr.Index(vm, copySlotMode) {
	case CopyEntries:
		v = value.ObjVal(vm.NewArray([]value.Value{vm.AtomVal(k), v}))
		fallthrough
	case CopyValues:
		if arr, isArr := vm.Heap[t].Kind.(*object.KindArray); isArr {
			arr.Items = append(arr.Items, v)
			vm.markContained(v)
		}
	case CopyAssign:
		vm.OpAccess = true
		werr := vm.SetObj(t, k, v)
		vm.OpAccess = false
		setter := vm.takeSetterHit()
		if werr != nil {
			return NativeStep{}, false, werr
		}
		if setter.Ok {
			fr.SetIndex(vm, copySlotCalling, copyCallSetter)
			step, err := fr.CallSlots(vm, setter.Val, target, v)
			return step, true, err
		}
	default:
		vm.Define(t, k, v)
	}
	return NativeStep{}, false, nil
}

// copyStringIndices defines a string's characters on t by index.
func (vm *VM) copyStringIndices(t value.Id, s value.Value) {
	units := utf16.Encode([]rune(vm.Text(s.Str)))
	for i := range units {
		key := vm.Strings.Intern(strconv.Itoa(i))
		vm.Define(t, key, vm.AllocStr(string(utf16.Decode(units[i:i+1]))))
	}
}

// copyExcluded reports whether k is among the copy's excluded keys.
func (vm *VM) copyExcluded(fr Frame, k object.Atom) bool {
	list := fr.Get(vm, copySlotExcluded)
	for i := 0; ; i++ {
		kv, ok := vm.listItem(list, i)
		if !ok {
			return false
		}
		if ek, err := vm.ToPropertyKey(kv); err == nil && ek == k {
			return true
		}
	}
}

// copyNextSource moves a copy on to its next source.
func (vm *VM) copyNextSource(fr Frame, i int) {
	fr.SetIndex(vm, copySlotSourceI, i+1)
	fr.Set(vm, copySlotKeys, value.Undef())
}

// listItem returns item i of the internal array list.
func (vm *VM) listItem(list value.Value, i int) (value.Value, bool) {
	// Item i of list when list is an array in range, otherwise false.
	id, ok := list.AsObj()
	if !ok || int(id) >= len(vm.Heap) {
		return value.Undef(), false
	}
	arr, ok := vm.Heap[id].Kind.(*object.KindArray)
	if !ok || i < 0 || i >= len(arr.Items) {
		return value.Undef(), false
	}
	return arr.Items[i], true
}
