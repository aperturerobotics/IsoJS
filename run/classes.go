package run

import (
	"fmt"
	"math"
)

// Error message for accessing 'this' or returning from a derived constructor before super().
const thisBeforeSuperMsg = "Must call super constructor in derived class before accessing 'this' or returning from derived constructor"

// Bitflags for DefineMethod.
const (
	// MethodFlagStatic marks a method installed on the constructor instead of the
	// prototype.
	MethodFlagStatic uint8 = 1 << 0
	// MethodFlagComputed marks a method whose key is popped from the stack.
	MethodFlagComputed uint8 = 1 << 1
	// MethodFlagGetter marks the getter half of an accessor.
	MethodFlagGetter uint8 = 1 << 2
	// MethodFlagSetter marks the setter half of an accessor.
	MethodFlagSetter uint8 = 1 << 3
	// MethodFlagAccessor is the mask of both accessor halves.
	MethodFlagAccessor uint8 = MethodFlagGetter | MethodFlagSetter
)

// Bitflags for GetSuper and PutSuper.
const (
	// SuperFlagKeepThis pushes this above the result of a super property read.
	SuperFlagKeepThis uint8 = 1 << 0
	// SuperFlagComputed marks a super property whose key is popped from the stack.
	SuperFlagComputed uint8 = 1 << 1
)

// Modes for NameByKey.
const (
	// NameKeyPlain names a function by its key alone.
	NameKeyPlain uint8 = 0
	// NameKeyGetter names a function by its key prefixed with "get ".
	NameKeyGetter uint8 = 1
	// NameKeySetter names a function by its key prefixed with "set ".
	NameKeySetter uint8 = 2
)

// SuperCallSpreadArgs signals that SuperCall's arguments are passed as an array on top of the stack.
const SuperCallSpreadArgs uint32 = math.MaxUint32

// SuperGetter holds a program getter and its receiver returned by GetSuper.
type SuperGetter struct {
	// Getter is the program getter the caller must invoke.
	Getter Value
	// Receiver is the this value to call Getter with.
	Receiver Value
}

// ClassOf returns the class flag (ClassNone, ClassBase, or ClassDerived) when v is a class constructor.
func (vm *VM) ClassOf(v Value) uint8 {
	// Return the closure prototype's class flag when v is a class constructor.
	id, ok := v.AsObj()
	if !ok || int(id) >= len(vm.Heap) {
		return ClassNone
	}
	o := vm.Heap[id]
	if o.Kind == KindClosure && o.Closure != nil && o.Closure.Proto != nil {
		return o.Closure.Proto.Class
	}
	return ClassNone
}

// ClassCallError builds the TypeError thrown when a class constructor is invoked without 'new'.
func (vm *VM) ClassCallError(id ID) Value {
	// Read the constructor's own name without running getters.
	nk := vm.Names.Name
	var name string
	if v := vm.Peek(id, nk); v.Kind == ValStr {
		name = vm.Text(v.Str)
	} else {
		name = vm.QuietString(v)
	}
	return vm.TypeError(fmt.Sprintf("Class constructor %s cannot be invoked without 'new'", name))
}

// ConstructClass executes new C(...) or super(...) for newTarget, pushing the constructor frame
// onto a fresh instance of newTarget.prototype (or newTarget itself when ctor is a derived class).
func (vm *VM) ConstructClass(ctor, newTarget ID, fpos, argc int) error {
	// Derived constructors receive newTarget as receiver until super() binds the instance.
	derived := vm.ClassOf(ObjValue(ctor)) == ClassDerived
	var thisVal Value
	if derived {
		thisVal = ObjValue(newTarget)
	} else {
		proto := vm.Realm.ObjectProto
		if p, ok := vm.GetObj(newTarget, vm.Names.Prototype).AsObj(); ok {
			proto = p
		}
		thisVal = ObjValue(vm.Alloc(NewObj(&proto, KindOrdinary)))
	}

	// Populate callee and receiver slots and enter the closure in constructing mode.
	vm.Stack[fpos] = PackSlot(ObjValue(ctor))
	vm.Stack[fpos+1] = PackSlot(thisVal)
	vm.Constructing = true
	err := vm.EnterClosure(ctor, fpos, argc)
	vm.Constructing = false
	return err
}

// ClassOp executes Op::Class: attaches a prototype to the constructor on top of the stack
// and wires inheritance when derived is true.
func (vm *VM) ClassOp(derived bool) error {
	// Pop constructor and validate superclass when derived.
	ctor, _ := vm.Pop().AsObj()
	var parent *ID
	if derived {
		p, err := vm.classParent()
		if err != nil {
			return err
		}
		parent = &p
	}

	// Determine the prototype of the new class's prototype object.
	protoOfProto := vm.Realm.ObjectProto
	if parent != nil {
		if pp, ok := vm.GetObj(*parent, vm.Names.Prototype).AsObj(); ok {
			protoOfProto = pp
		}
	}
	proto := vm.Alloc(NewObj(&protoOfProto, KindOrdinary))
	if parent != nil {
		p := *parent
		vm.Heap[ctor].Proto = &p
	}

	// Wire home object, prototype, and constructor back-reference, then push [ctor, proto].
	if o := vm.Heap[ctor]; o.Kind == KindClosure && o.Closure != nil {
		o.Closure.Home = ObjValue(proto)
	}
	vm.DefineFlags(ctor, vm.Names.Prototype, ObjValue(proto), PropFixed)
	vm.DefineFlags(proto, vm.Names.Constructor, ObjValue(ctor), PropHidden)
	vm.Push(ObjValue(ctor))
	vm.Push(ObjValue(proto))
	return nil
}

// classParent pops and validates the superclass value for class extends.
func (vm *VM) classParent() (ID, error) {
	// Only classes and Error constructors may be extended; null and other built-ins are rejected.
	parent := vm.Pop()
	if parent.Kind == ValNull {
		return 0, ThrowValue(vm.TypeError("Classes extending null are not supported."))
	}
	if id, ok := parent.AsObj(); ok && int(id) < len(vm.Heap) {
		if vm.ClassOf(parent) != ClassNone {
			return id, nil
		}
		if _, isErr := vm.ErrorCtorProto(id); isErr {
			return id, nil
		}
		o := vm.Heap[id]
		if o.Kind == KindNative && o.Native != nil && o.Native.Ctor {
			var name string
			if v := vm.Peek(id, vm.Names.Name); v.Kind == ValStr {
				name = vm.Text(v.Str)
			} else {
				name = vm.QuietString(v)
			}
			return 0, ThrowValue(vm.TypeError(fmt.Sprintf(
				"Extending the built-in %s is not supported. Only classes and Error types can be extended.",
				name,
			)))
		}
	}
	desc := vm.DescribeValue(parent)
	return 0, ThrowValue(vm.TypeError(fmt.Sprintf(
		"Class extends value %s is not a constructor or null.",
		desc,
	)))
}

// ErrorCtorProto returns (id, true) when id is a registered Error constructor.
func (vm *VM) ErrorCtorProto(id ID) (ID, bool) {
	if vm.IsErrorCtor(id) {
		return id, true
	}
	return 0, false
}

// DefineFlags sets a property's value and attribute flags on id, replacing any existing entry.
func (vm *VM) DefineFlags(id ID, key Atom, val Value, flags uint8) {
	if int(id) >= len(vm.Heap) {
		return
	}
	vm.markContained(val)
	vm.Heap[id].Props.SetOrPush(key, val, flags)
}

// DefineMethod executes Op::DefineMethod, installing a method or accessor on the class or prototype.
func (vm *VM) DefineMethod(key Atom, flags uint8) error {
	// Pop method closure and resolve computed key when requested.
	fn := vm.Pop()
	if flags&MethodFlagComputed != 0 {
		k := vm.Pop()
		resolved, err := vm.KeyOf(k)
		if err != nil {
			return err
		}
		key = resolved
	}

	// Static members bind to the constructor at stack[n-2]; instance members bind to proto at stack[n-1].
	n := len(vm.Stack)
	at := n - 1
	if flags&MethodFlagStatic != 0 {
		at = n - 2
	}
	home, _ := vm.Stack[at].Get().AsObj()
	fid, ok := fn.AsObj()
	if !ok {
		return nil
	}

	// Set the closure's home object and reject static 'prototype' on classes.
	if o := vm.Heap[fid]; o.Kind == KindClosure && o.Closure != nil {
		o.Closure.Home = ObjValue(home)
	}
	if key == vm.Names.Prototype && vm.ClassOf(ObjValue(home)) != ClassNone {
		return ThrowValue(vm.TypeError("Classes may not have a static property named 'prototype'."))
	}

	// Name the method or accessor and install it on the home object.
	shown := vm.KeyShown(key)
	nk := vm.Names.Name
	if flags&MethodFlagAccessor == 0 {
		vm.DefineFlags(fid, nk, vm.StrVal(shown), 0)
		vm.DefineFlags(home, key, fn, PropHidden)
		return nil
	}

	// Name an accessor with its get or set prefix and install it as that half of
	// the pair.
	isSetter := flags&MethodFlagSetter != 0
	prefix := "get"
	if isSetter {
		prefix = "set"
	}
	vm.DefineFlags(fid, nk, vm.StrVal(prefix+" "+shown), 0)
	vm.DefineAccessorHalf(home, key, isSetter, fn, false)
	return nil
}

// KeyShown returns the function-name display form of key (e.g. "[Symbol.iterator]" for symbols).
func (vm *VM) KeyShown(key Atom) string {
	if key <= SymLast {
		return SymbolShown(key)
	}
	return vm.KeyText(key)
}

// NameByKey executes Op::NameByKey: names the closure on top of the stack using the key beneath it,
// unless it is a class with its own static 'name' member.
func (vm *VM) NameByKey(mode uint8) error {
	// Skip non-closures and classes that already declare a static 'name' member.
	n := len(vm.Stack)
	fid, ok := vm.Stack[n-1].Get().AsObj()
	if !ok || int(fid) >= len(vm.Heap) {
		return nil
	}
	if vm.Heap[fid].Kind != KindClosure || vm.hasStaticName(fid) {
		return nil
	}

	// Compute the formatted name from the key under the closure and define it.
	key, err := vm.KeyOf(vm.Stack[n-2].Get())
	if err != nil {
		return err
	}
	shown := vm.KeyShown(key)
	name := shown
	if mode == NameKeyGetter {
		name = "get " + shown
	} else if mode == NameKeySetter {
		name = "set " + shown
	}
	vm.DefineFlags(fid, vm.Names.Name, vm.StrVal(name), 0)
	return nil
}

// hasStaticName reports whether a class defines its own static 'name' member.
func (vm *VM) hasStaticName(fid ID) bool {
	if vm.ClassOf(ObjValue(fid)) == ClassNone {
		return false
	}
	p := vm.Heap[fid].Props.Prop(vm.Names.Name)
	if p == nil {
		return false
	}
	return p.Flags&PropAccessor != 0 || p.Val.Kind != ValStr
}

// SetFields executes Op::SetFields, wiring a class's instance field initializer closure.
func (vm *VM) SetFields() {
	// Pop field initializer and bind its home to proto, then attach it to ctor.
	fn := vm.Pop()
	n := len(vm.Stack)
	ctor := vm.Stack[n-2].Get()
	proto := vm.Stack[n-1].Get()
	if fid, ok := fn.AsObj(); ok && vm.Heap[fid].Kind == KindClosure && vm.Heap[fid].Closure != nil {
		vm.Heap[fid].Closure.Home = proto
	}
	if cid, ok := ctor.AsObj(); ok && vm.Heap[cid].Kind == KindClosure && vm.Heap[cid].Closure != nil {
		vm.Heap[cid].Closure.Fields = fn
	}
}

// InitFields executes Op::InitFields: calls the class's field initializer on 'this' (on top of stack),
// or pushes undefined when the class has no instance fields. Returns true when a call frame was pushed.
func (vm *VM) InitFields(callee Value) (bool, error) {
	// Look up the callee's field initializer closure.
	thisVal := vm.Pop()
	fields := UndefValue()
	if id, ok := callee.AsObj(); ok && int(id) < len(vm.Heap) {
		if o := vm.Heap[id]; o.Kind == KindClosure && o.Closure != nil {
			fields = o.Closure.Fields
		}
	}
	if fields.Kind == ValUndef {
		vm.Push(UndefValue())
		return false, nil
	}
	vm.Push(fields)
	vm.Push(thisVal)
	return vm.CallOp(0)
}

// InitStatic executes Op::InitStatic: calls the static initializer function with the constructor as home and receiver.
func (vm *VM) InitStatic() (bool, error) {
	// Pop [ctor, fn], attach ctor as fn's home, and invoke fn with ctor as receiver.
	fn := vm.Pop()
	ctor := vm.Pop()
	if fid, ok := fn.AsObj(); ok && vm.Heap[fid].Kind == KindClosure && vm.Heap[fid].Closure != nil {
		vm.Heap[fid].Closure.Home = ctor
	}
	vm.Push(fn)
	vm.Push(ctor)
	return vm.CallOp(0)
}

// SuperCall executes Op::SuperCall in the frame at base, constructing the parent class for newTarget.
func (vm *VM) SuperCall(base int, argc uint32, nt uint32) (bool, error) {
	// Collect arguments from either a spread array or the top argc stack slots.
	var args []Value
	if argc == SuperCallSpreadArgs {
		if id, ok := vm.Pop().AsObj(); ok && int(id) < len(vm.Heap) && vm.Heap[id].Kind == KindArray {
			args = WithoutHoles(vm.Heap[id].ArrayItems)
		}
	} else {
		start := len(vm.Stack) - int(argc)
		args = make([]Value, int(argc))
		for i := range args {
			args[i] = vm.Stack[start+i].Get()
		}
		vm.Stack = vm.Stack[:start]
	}

	// Prepare the call frame layout [callee, receiver, args...] above the current stack.
	newTarget, _ := vm.Stack[base+int(nt)].Get().AsObj()
	callee, _ := vm.Stack[base-2].Get().AsObj()
	parent := vm.Heap[callee].Proto
	fpos := len(vm.Stack)
	vm.Push(UndefValue())
	vm.Push(UndefValue())
	for _, a := range args {
		vm.Push(a)
	}

	// Dispatch to class construction, Error construction, or throw if parent is not constructible.
	if parent != nil && vm.ClassOf(ObjValue(*parent)) != ClassNone {
		if err := vm.ConstructClass(*parent, newTarget, fpos, len(args)); err != nil {
			return false, err
		}
		return true, nil
	}
	if parent != nil {
		if _, isErr := vm.ErrorCtorProto(*parent); isErr {
			vm.Stack[fpos] = PackSlot(ObjValue(*parent))
			ntCopy := newTarget
			vm.NewTarget = &ntCopy
			pushed, err := vm.ConstructOp(len(args))
			vm.NewTarget = nil
			return pushed, err
		}
	}

	// Drop the call frame and throw, naming the parent that is not constructible.
	vm.Stack = vm.Stack[:fpos]
	pVal := NullValue()
	if parent != nil {
		pVal = ObjValue(*parent)
	}
	desc := vm.DescribeValue(pVal)
	return false, ThrowValue(vm.TypeError(fmt.Sprintf(
		"Super constructor %s of anonymous class is not a constructor",
		desc,
	)))
}

// SuperBind executes Op::SuperBind: verifies super() has not already initialized 'this'.
func (vm *VM) SuperBind() error {
	thisVal := vm.Pop()
	if thisVal.Kind != ValUninit {
		return ThrowValue(vm.ReferenceError("Super constructor may only be called once"))
	}
	return nil
}

// superBase resolves the prototype object that super.x reads from or writes to.
func (vm *VM) superBase(home Value) (ID, error) {
	if h, ok := home.AsObj(); ok && int(h) < len(vm.Heap) && vm.Heap[h].Proto != nil {
		return *vm.Heap[h].Proto, nil
	}
	return 0, ThrowValue(vm.TypeError("Cannot use 'super' here: the home object has no prototype."))
}

// GetSuper executes Op::GetSuper: resolves super.key with 'this' as receiver.
// Returns a non-nil SuperGetter when a program getter must be invoked by the caller.
func (vm *VM) GetSuper(key Atom, flags uint8) (*SuperGetter, error) {
	// Resolve computed key if flagged, then pop receiver and home object.
	if flags&SuperFlagComputed != 0 {
		k := vm.Pop()
		resolved, err := vm.KeyOf(k)
		if err != nil {
			return nil, err
		}
		key = resolved
	}
	thisVal := vm.Pop()
	home := vm.Pop()
	proto, err := vm.superBase(home)
	if err != nil {
		return nil, err
	}

	// Read along the super prototype chain with 'this' as the getter receiver.
	v := vm.readWithReceiver(proto, key, thisVal)
	if v.Kind == ValUninit {
		return nil, ThrowValue(vm.AccessorError(proto, key))
	}
	if vm.GetterHit != nil {
		g := *vm.GetterHit
		vm.GetterHit = nil
		return &SuperGetter{Getter: g, Receiver: thisVal}, nil
	}
	vm.Push(v)
	if flags&SuperFlagKeepThis != 0 {
		vm.Push(thisVal)
	}
	return nil, nil
}

// readWithReceiver reads key along proto's prototype chain using receiver for any getter.
func (vm *VM) readWithReceiver(proto ID, key Atom, receiver Value) Value {
	// Walk prototype chain; program getters are reported via vm.GetterHit.
	cur := &proto
	for cur != nil {
		c := *cur
		if int(c) >= len(vm.Heap) {
			break
		}
		if p := vm.Heap[c].Props.Prop(key); p != nil {
			if p.Flags&PropAccessor == 0 {
				if p.Val.Kind == ValUninit {
					return vm.CompanionValue(receiver, key)
				}
				return p.Val
			}
			vm.OpAccess = true
			v := vm.AccessorRead(p.Val, receiver, key)
			vm.OpAccess = false
			return v
		}
		if vm.HasOwn(c, key) {
			return vm.GetObj(c, key)
		}
		cur = vm.Heap[c].Proto
	}
	return UndefValue()
}

// PutSuper executes Op::PutSuper: writes a value via super.key.
// Returns a non-nil SuperSetter when a program setter must be invoked by the caller.
func (vm *VM) PutSuper(key Atom, flags uint8) (*SuperSetter, error) {
	// Pop value, optional computed key, receiver, and home object.
	v := vm.Pop()
	if flags&SuperFlagComputed != 0 {
		k := vm.Pop()
		resolved, err := vm.KeyOf(k)
		if err != nil {
			return nil, err
		}
		key = resolved
	}
	thisVal := vm.Pop()
	home := vm.Pop()
	proto, err := vm.superBase(home)
	if err != nil {
		return nil, err
	}

	// If an accessor exists on the super chain, invoke its setter (or throw if getter-only).
	if pair, isBuiltin, found := vm.slotOnChain(proto, key); found {
		if isBuiltin {
			return nil, ThrowValue(vm.TypeError(fmt.Sprintf("Cannot set property %s, which has only a getter.", vm.KeyText(key))))
		}
		setter := vm.PairOf(pair).Set
		if setter.Kind == ValUndef {
			return nil, ThrowValue(vm.TypeError(fmt.Sprintf("Cannot set property %s, which has only a getter.", vm.KeyText(key))))
		}
		if vm.IsCompanion(setter) {
			id, _ := setter.AsObj()
			if err := vm.CompanionSet(thisVal, []Value{v}, id); err != nil {
				return nil, err
			}
			vm.Push(v)
			return nil, nil
		}
		return &SuperSetter{Setter: setter, Receiver: thisVal, Value: v}, nil
	}

	// No super accessor: write directly onto 'this' if it is an object.
	if thisVal.Kind != ValObj {
		return nil, ThrowValue(vm.TypeError(fmt.Sprintf(
			"Cannot set property %s of %s.",
			vm.KeyText(key),
			vm.DescribeValue(thisVal),
		)))
	}
	if err := vm.CheckAssignmentAt(thisVal, key, v); err != nil {
		return nil, err
	}
	setter, err := vm.OpWriteComputed(thisVal, key, v, flags&SuperFlagComputed != 0)
	if err != nil {
		return nil, err
	}
	if setter != nil {
		return &SuperSetter{Setter: *setter, Receiver: thisVal, Value: v}, nil
	}
	vm.Push(v)
	return nil, nil
}

// slotOnChain finds the first accessor property for key on id's prototype chain.
func (vm *VM) slotOnChain(id ID, key Atom) (Value, bool, bool) {
	// Stop at the first data property or accessor along the prototype chain.
	cur := &id
	for cur != nil {
		c := *cur
		if int(c) >= len(vm.Heap) {
			break
		}
		if p := vm.Heap[c].Props.Prop(key); p != nil {
			if p.Flags&PropAccessor != 0 {
				return p.Val, false, true
			}
			if p.Val.Kind == ValUninit {
				return UndefValue(), true, true
			}
			return UndefValue(), false, false
		}
		if vm.HasOwn(c, key) {
			return UndefValue(), false, false
		}
		cur = vm.Heap[c].Proto
	}
	return UndefValue(), false, false
}

// CtorReturn executes Op::CtorReturn, applying ECMAScript constructor return rules.
func (vm *VM) CtorReturn(derived bool) error {
	// Object returns override 'this'; derived constructors reject non-object, non-undefined returns.
	thisVal := vm.Pop()
	v := vm.Pop()
	if v.Kind == ValObj {
		vm.Push(v)
		return nil
	}
	if derived {
		if v.Kind != ValUndef {
			return ThrowValue(vm.TypeError("Derived constructors may only return object or undefined"))
		}
		if thisVal.Kind == ValUninit {
			return ThrowValue(vm.ReferenceError(thisBeforeSuperMsg))
		}
	}
	vm.Push(thisVal)
	return nil
}

// ThisBeforeSuper returns the ReferenceError for accessing 'this' before super() in a derived constructor.
func (vm *VM) ThisBeforeSuper() Value {
	return vm.ReferenceError(thisBeforeSuperMsg)
}

// DefineClassField executes Op::DefineClassField (CreateDataPropertyOrThrow).
func (vm *VM) DefineClassField(key Atom, computed bool) error {
	// Pop field value and optional computed key, then define an enumerable, writable, configurable property.
	v := vm.Pop()
	if computed {
		k := vm.Pop()
		resolved, err := vm.KeyOf(k)
		if err != nil {
			return err
		}
		key = resolved
	}
	id, ok := vm.Top().AsObj()
	if !ok {
		return nil
	}

	// Define the field as an enumerable, writable, configurable data property.
	t := true
	desc := &Descriptor{
		Value:        &v,
		Writable:     &t,
		Enumerable:   &t,
		Configurable: &t,
	}
	defined, err := vm.DefineOwnProperty(id, key, desc)
	if err != nil {
		return err
	}
	if !defined {
		return ThrowValue(vm.TypeError(fmt.Sprintf("Cannot define property %s.", vm.KeyText(key))))
	}
	return nil
}

// HomeOf returns the home object of a closure callee, or undefined if none.
func (vm *VM) HomeOf(callee Value) Value {
	id, ok := callee.AsObj()
	if !ok || int(id) >= len(vm.Heap) {
		return UndefValue()
	}
	if o := vm.Heap[id]; o.Kind == KindClosure && o.Closure != nil {
		return o.Closure.Home
	}
	return UndefValue()
}

// ownName returns a function's own string 'name' property, or empty string if absent/non-string.
func (vm *VM) ownName(id ID) string {
	slot := vm.OwnSlotOf(id, vm.Names.Name)
	if slot != nil && slot.Kind == SlotData && slot.Value.Kind == ValStr {
		return vm.Text(slot.Value.Str)
	}
	return ""
}

// ClassShown formats a class for console output: "[class A]" or "[class B extends A]".
func (vm *VM) ClassShown(id ID) string {
	// Read class name (defaulting to "(anonymous)") and parent name for derived classes.
	name := vm.ownName(id)
	if name == "" {
		name = "(anonymous)"
	}
	var parent string
	if p := vm.Heap[id].Proto; p != nil && vm.ClassOf(ObjValue(id)) == ClassDerived && vm.Heap[*p].IsCallable() {
		parent = vm.ownName(*p)
	}
	if parent == "" {
		return fmt.Sprintf("[class %s]", name)
	}
	return fmt.Sprintf("[class %s extends %s]", name, parent)
}

// InstanceClassName returns the class name for an instance from its prototype's own constructor,
// without invoking program code.
func (vm *VM) InstanceClassName(id ID) (string, bool) {
	// Inspect proto's own data 'constructor' property and verify it is a named class.
	if int(id) >= len(vm.Heap) || vm.Heap[id].Proto == nil {
		return "", false
	}
	proto := *vm.Heap[id].Proto
	p := vm.Heap[proto].Props.Prop(vm.Names.Constructor)
	if p == nil || p.Flags&PropAccessor != 0 {
		return "", false
	}
	ctorID, ok := p.Val.AsObj()
	if !ok || vm.ClassOf(p.Val) == ClassNone {
		return "", false
	}

	// Report no name for a class that has none.
	name := vm.ownName(ctorID)
	if name == "" {
		return "", false
	}
	return name, true
}
