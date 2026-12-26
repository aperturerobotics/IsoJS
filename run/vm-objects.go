package run

import (
	"math"
)

// ---------------------------------------------------------------------------
// Property lookup
// ---------------------------------------------------------------------------

// maxArrayIndex is the largest valid array index (2^32 - 2).
const maxArrayIndex = 1<<32 - 2

// arrayIndex parses key as a canonical array index.
func (vm *VM) arrayIndex(key Atom) (int, bool) {
	// A symbol is no index.
	if key <= SymLast {
		return 0, false
	}

	// Accept only canonical decimal text of a number up to the largest
	// index that also fits the platform int, which on a 32 bit target no
	// array there could reach.
	text := vm.Atoms.Text(key)
	if len(text) == 0 || len(text) > 10 || (len(text) > 1 && text[0] == '0') {
		return 0, false
	}
	var n uint64
	for i := range len(text) {
		c := text[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + uint64(c-'0')
	}
	if n > maxArrayIndex || n > math.MaxInt {
		return 0, false
	}
	return int(n), true
}

// hasItems reports whether an object keeps indexed items (arrays and arguments objects).
func hasItems(o *Obj) bool { return o.Kind == KindArray || o.Kind == KindArguments }

// exoticOwn reads an own property an object holds outside its property list: an array's items and length.
func (vm *VM) exoticOwn(id ID, key Atom) (Value, bool) {
	// Answer length and present items for array-like objects; others hold nothing
	// outside their properties.
	o := vm.Heap[id]
	if !hasItems(o) {
		return UndefValue(), false
	}
	if key == vm.Names.Length {
		return NumValue(float64(len(o.ArrayItems))), true
	}
	if i, ok := vm.arrayIndex(key); ok && i < len(o.ArrayItems) && o.ArrayItems[i].Kind != ValUninit {
		return o.ArrayItems[i], true
	}
	return UndefValue(), false
}

// HasOwn reports whether id has an own property key.
func (vm *VM) HasOwn(id ID, key Atom) bool {
	if int(id) >= len(vm.Heap) {
		return false
	}
	if vm.Heap[id].Props.Find(key) >= 0 {
		return true
	}
	_, ok := vm.exoticOwn(id, key)
	return ok
}

// OwnSlotOf returns id's own property key as a descriptor read sees it, or nil.
func (vm *VM) OwnSlotOf(id ID, key Atom) *OwnSlot {
	if int(id) >= len(vm.Heap) {
		return nil
	}
	if p := vm.Heap[id].Props.Prop(key); p != nil {
		kind := SlotData
		if p.Flags&PropAccessor != 0 {
			kind = SlotAccessor
		}
		return &OwnSlot{Kind: kind, Value: p.Val, Flags: p.Flags}
	}
	if v, ok := vm.exoticOwn(id, key); ok {
		return &OwnSlot{Kind: SlotData, Value: v}
	}
	return nil
}

// Peek reads id's own data property key without calling anything; accessors and absent keys read undefined.
func (vm *VM) Peek(id ID, key Atom) Value {
	if s := vm.OwnSlotOf(id, key); s != nil && s.Kind == SlotData && s.Value.Kind != ValUninit {
		return s.Value
	}
	return UndefValue()
}

// lookupData reads key along id's prototype chain, data properties only (accessors read undefined).
func (vm *VM) lookupData(id ID, key Atom) Value {
	for cur := &id; cur != nil && int(*cur) < len(vm.Heap); cur = vm.Heap[*cur].Proto {
		if s := vm.OwnSlotOf(*cur, key); s != nil {
			if s.Kind == SlotData && s.Value.Kind != ValUninit {
				return s.Value
			}
			return UndefValue()
		}
	}
	return UndefValue()
}

// GetObj reads key along id's prototype chain as [[Get]] does with id as receiver. Getters run; what a
// getter throws reads as undefined (a read that must see throws uses GetStepping).
func (vm *VM) GetObj(id ID, key Atom) Value {
	for cur := &id; cur != nil && int(*cur) < len(vm.Heap); cur = vm.Heap[*cur].Proto {
		c := *cur
		if p := vm.Heap[c].Props.Prop(key); p != nil {
			if p.Flags&PropAccessor != 0 {
				return vm.AccessorRead(p.Val, ObjValue(id), key)
			}
			if p.Val.Kind == ValUninit {
				return vm.CompanionValue(ObjValue(id), key)
			}
			return p.Val
		}
		if v, ok := vm.exoticOwn(c, key); ok {
			return v
		}
	}
	return UndefValue()
}

// GetStepping reads key along id's prototype chain. A program getter is not called: its call
// [getter, receiver] is pushed and the result asks the dispatch loop to make it.
func (vm *VM) GetStepping(id ID, key Atom) (Got, error) {
	return vm.getSteppingFrom(id, ObjValue(id), key)
}

// getSteppingFrom is GetStepping starting at start with receiver as the getters' this.
func (vm *VM) getSteppingFrom(start ID, receiver Value, key Atom) (Got, error) {
	// Find the first own property along the chain.
	for cur := &start; cur != nil && int(*cur) < len(vm.Heap); cur = vm.Heap[*cur].Proto {
		c := *cur
		p := vm.Heap[c].Props.Prop(key)
		if p == nil {
			if v, ok := vm.exoticOwn(c, key); ok {
				return Got{Kind: GotValue, Value: v}, nil
			}
			continue
		}
		if p.Flags&PropAccessor == 0 {
			if p.Val.Kind == ValUninit {
				return Got{Kind: GotValue, Value: vm.CompanionValue(receiver, key)}, nil
			}
			return Got{Kind: GotValue, Value: p.Val}, nil
		}

		// An accessor: natives run now, program getters are handed to the loop.
		getter := vm.PairOf(p.Val).Get
		gid, ok := getter.AsObj()
		if !ok {
			return Got{Kind: GotValue, Value: UndefValue()}, nil
		}
		if vm.Heap[gid].Kind == KindNative {
			v, err := vm.callNative(gid, receiver, nil, nil)
			return Got{Kind: GotValue, Value: v}, err
		}
		vm.Push(getter)
		vm.Push(receiver)
		return Got{Kind: GotCall, Step: StepCall(0)}, nil
	}
	return Got{Kind: GotValue, Value: UndefValue()}, nil
}

// GetSteppingValue is GetStepping for any value: strings read their characters and length, nullish
// values throw, and other primitives read undefined.
func (vm *VM) GetSteppingValue(v Value, key Atom) (Got, error) {
	switch v.Kind {
	case ValObj:
		return vm.GetStepping(v.Obj, key)
	case ValUndef, ValNull:
		return Got{}, ThrowValue(vm.TypeError(
			"Cannot read properties of " + vm.QuietString(v) + " (reading '" + vm.KeyShown(key) + "')"))
	case ValStr:
		s := vm.Text(v.Str)
		if key == vm.Names.Length {
			return Got{Kind: GotValue, Value: NumValue(float64(utf16Len(s)))}, nil
		}
		if i, ok := vm.arrayIndex(key); ok {
			if isASCIIString(s) {
				if i < len(s) {
					return Got{Kind: GotValue, Value: vm.StrVal(s[i : i+1])}, nil
				}
			} else if units := utf16Units(s); i < len(units) {
				return Got{Kind: GotValue, Value: vm.StrVal(unitsText(units[i : i+1]))}, nil
			}
		}
	}
	return Got{Kind: GotValue, Value: UndefValue()}, nil
}

// ---------------------------------------------------------------------------
// Accessors
// ---------------------------------------------------------------------------

// PairOf returns the getter and setter an accessor property's value holds.
func (vm *VM) PairOf(v Value) AccessorPair {
	if id, ok := v.AsObj(); ok && int(id) < len(vm.Heap) && vm.Heap[id].Pair != nil {
		return *vm.Heap[id].Pair
	}
	return AccessorPair{Get: UndefValue(), Set: UndefValue()}
}

// DefineAccessorHalf installs fn as key's getter (or setter, when isSetter) on id, keeping the other half
// of an existing accessor.
func (vm *VM) DefineAccessorHalf(id ID, key Atom, isSetter bool, fn Value, enumerable bool) {
	// Reuse the existing pair object so the other half survives.
	flags := PropAccessor
	if !enumerable {
		flags |= PropHidden
	}
	if p := vm.Heap[id].Props.Prop(key); p != nil && p.Flags&PropAccessor != 0 {
		if pid, ok := p.Val.AsObj(); ok && vm.Heap[pid].Pair != nil {
			if isSetter {
				vm.Heap[pid].Pair.Set = fn
			} else {
				vm.Heap[pid].Pair.Get = fn
			}
			vm.markContained(fn)
			p.Flags = flags
			return
		}
	}
	pair := &AccessorPair{Get: UndefValue(), Set: UndefValue()}
	if isSetter {
		pair.Set = fn
	} else {
		pair.Get = fn
	}
	vm.markContained(fn)
	pid := vm.Alloc(&Obj{Kind: KindAccessorPair, Pair: pair})
	vm.DefineFlags(id, key, ObjValue(pid), flags)
}

// AccessorRead runs the getter of the accessor pair for receiver. Under OpAccess a program getter is not
// called but handed back in GetterHit. What a getter throws reads as undefined.
func (vm *VM) AccessorRead(pair Value, receiver Value, _ Atom) Value {
	// Read a missing getter as undefined, and under OpAccess record a program
	// getter instead of calling it.
	getter := vm.PairOf(pair).Get
	gid, ok := getter.AsObj()
	if !ok || int(gid) >= len(vm.Heap) {
		return UndefValue()
	}
	if vm.OpAccess && vm.Heap[gid].Kind == KindClosure {
		g := getter
		vm.GetterHit = &g
		return UndefValue()
	}
	v, err := vm.Call(getter, receiver, nil)
	if err != nil {
		return UndefValue()
	}
	return v
}

// IsCompanion reports whether v is a built-in accessor half that serves receivers of its own kind.
func (vm *VM) IsCompanion(v Value) bool {
	id, ok := v.AsObj()
	if !ok || int(id) >= len(vm.Heap) {
		return false
	}
	o := vm.Heap[id]
	return o.Kind == KindNative && o.Native != nil && o.Native.Companion
}

// CompanionValue reads a built-in accessor slot (a data slot holding the uninitialized marker) for receiver:
// what the receiver holds itself, or the uninitialized marker when it does not have it.
func (vm *VM) CompanionValue(receiver Value, key Atom) Value {
	if id, ok := receiver.AsObj(); ok && int(id) < len(vm.Heap) {
		if v, ok := vm.exoticOwn(id, key); ok {
			return v
		}
	}
	return UninitValue()
}

// CompanionSet runs the built-in setter id on this with args.
func (vm *VM) CompanionSet(this Value, args []Value, id ID) error {
	_, err := vm.callNative(id, this, args, nil)
	return err
}

// ---------------------------------------------------------------------------
// Property writes
// ---------------------------------------------------------------------------

// CheckAssignmentAt rejects an assignment of key on target that strict mode forbids: a read-only own
// property, or a new property on a non-extensible object.
func (vm *VM) CheckAssignmentAt(target Value, key Atom, _ Value) error {
	// Ignore non-object targets and reject writes to a read-only own property.
	id, ok := target.AsObj()
	if !ok || int(id) >= len(vm.Heap) {
		return nil
	}
	if p := vm.Heap[id].Props.Prop(key); p != nil {
		if p.Flags&PropAccessor == 0 && p.Flags&PropReadOnly != 0 {
			return ThrowValue(vm.TypeError(
				"Cannot assign to read only property '" + vm.KeyShown(key) + "' of object"))
		}
		return nil
	}
	if vm.Heap[id].NotExtensible && !vm.HasOwn(id, key) {
		return ThrowValue(vm.TypeError(
			"Cannot add property " + vm.KeyShown(key) + ", object is not extensible"))
	}
	return nil
}

// OpWriteComputed writes target[key] = v as an assignment does. A program setter on the chain is not
// called but returned for the caller to call; native setters run now.
func (vm *VM) OpWriteComputed(target Value, key Atom, v Value, _ bool) (*Value, error) {
	// Fail with a TypeError that names the key when the target is not an object.
	id, ok := target.AsObj()
	if !ok || int(id) >= len(vm.Heap) {
		return nil, ThrowValue(vm.TypeError(
			"Cannot set property " + vm.KeyShown(key) + " of " + vm.DescribeValue(target) + "."))
	}

	// An accessor or read-only data property along the chain decides the write.
	for cur := &id; cur != nil && int(*cur) < len(vm.Heap); cur = vm.Heap[*cur].Proto {
		p := vm.Heap[*cur].Props.Prop(key)
		if p == nil {
			continue
		}
		if p.Flags&PropAccessor != 0 {
			setter := vm.PairOf(p.Val).Set
			sid, ok := setter.AsObj()
			if !ok {
				return nil, ThrowValue(vm.TypeError(
					"Cannot set property " + vm.KeyShown(key) + " of " + vm.DescribeValue(target) + " which has only a getter"))
			}
			if vm.Heap[sid].Kind == KindNative {
				_, err := vm.callNative(sid, target, []Value{v}, nil)
				return nil, err
			}
			return &setter, nil
		}
		if p.Flags&PropReadOnly != 0 {
			return nil, ThrowValue(vm.TypeError(
				"Cannot assign to read only property '" + vm.KeyShown(key) + "' of object"))
		}
		break
	}
	if err := vm.CheckAssignmentAt(target, key, v); err != nil {
		return nil, err
	}
	vm.writeOwn(id, key, v)
	return nil, nil
}

// writeOwn stores v as id's own key, into its items when key is an index of an array.
func (vm *VM) writeOwn(id ID, key Atom, v Value) {
	// Write an index of an array-like object into its items, padding any gap with
	// holes.
	o := vm.Heap[id]
	if hasItems(o) {
		if i, ok := vm.arrayIndex(key); ok {
			for len(o.ArrayItems) <= i {
				o.ArrayItems = append(o.ArrayItems, UninitValue())
			}
			o.ArrayItems[i] = v
			vm.markContained(v)
			return
		}
	}
	flags := uint8(0)
	if p := o.Props.Prop(key); p != nil {
		flags = p.Flags
	}
	vm.DefineFlags(id, key, v, flags)
}

// DefineOwnProperty defines key on id from desc as [[DefineOwnProperty]] does, reporting whether it could.
func (vm *VM) DefineOwnProperty(id ID, key Atom, desc *Descriptor) (bool, error) {
	// Load the object and note whether desc defines an accessor.
	o := vm.Heap[id]
	isAccessor := desc.Get != nil || desc.Set != nil

	// Indexed items of arrays take plain data definitions directly.
	if hasItems(o) && !isAccessor && vm.Heap[id].Props.Find(key) < 0 {
		if _, ok := vm.arrayIndex(key); ok && descIsPlain(desc) {
			if o.NotExtensible && !vm.HasOwn(id, key) {
				return false, nil
			}
			val := UndefValue()
			if desc.Value != nil {
				val = *desc.Value
			}
			vm.writeOwn(id, key, val)
			return true, nil
		}
	}

	// Add a missing property only when the object is extensible.
	p := o.Props.Prop(key)
	if p == nil {
		if o.NotExtensible {
			return false, nil
		}
		vm.applyDescriptor(id, key, desc, PropFixed)
		return true, nil
	}

	// A non-configurable property only takes changes that keep it as it is.
	if p.Flags&PropSealed != 0 {
		if boolOr(desc.Configurable, false) {
			return false, nil
		}
		if desc.Enumerable != nil && *desc.Enumerable == (p.Flags&PropHidden != 0) {
			return false, nil
		}
		wasAccessor := p.Flags&PropAccessor != 0
		if isAccessor != wasAccessor && (isAccessor || desc.Value != nil || desc.Writable != nil) {
			return false, nil
		}
		if !wasAccessor && p.Flags&PropReadOnly != 0 {
			if boolOr(desc.Writable, false) || (desc.Value != nil && !SameValue(*desc.Value, p.Val)) {
				return false, nil
			}
		}
	}
	vm.applyDescriptor(id, key, desc, p.Flags)
	return true, nil
}

// descIsPlain reports whether desc defines an enumerable, writable, configurable data property.
func descIsPlain(desc *Descriptor) bool {
	return boolOr(desc.Writable, false) && boolOr(desc.Enumerable, false) && boolOr(desc.Configurable, false)
}

// boolOr returns *b, or def when b is absent.
func boolOr(b *bool, def bool) bool {
	if b == nil {
		return def
	}
	return *b
}

// applyDescriptor writes desc onto key, absent attributes keeping those of current.
func (vm *VM) applyDescriptor(id ID, key Atom, desc *Descriptor, current uint8) {
	// Start from the current flags minus accessor state and apply the enumerable
	// and configurable attributes.
	flags := current &^ (PropAccessor | PropPendingStack)
	setFlag := func(attr *bool, flag uint8, clearWhenTrue bool) {
		if attr == nil {
			return
		}
		if *attr == clearWhenTrue {
			flags &^= flag
		} else {
			flags |= flag
		}
	}
	setFlag(desc.Enumerable, PropHidden, true)
	setFlag(desc.Configurable, PropSealed, true)

	// Accessor descriptors install a pair; data descriptors a value.
	if desc.Get != nil || desc.Set != nil {
		pair := vm.PairOf(UndefValue())
		if p := vm.Heap[id].Props.Prop(key); p != nil && p.Flags&PropAccessor != 0 {
			pair = vm.PairOf(p.Val)
		}
		if desc.Get != nil {
			pair.Get = *desc.Get
		}
		if desc.Set != nil {
			pair.Set = *desc.Set
		}
		vm.markContained(pair.Get)
		vm.markContained(pair.Set)
		pid := vm.Alloc(&Obj{Kind: KindAccessorPair, Pair: &pair})
		vm.DefineFlags(id, key, ObjValue(pid), (flags&^PropReadOnly)|PropAccessor)
		return
	}
	setFlag(desc.Writable, PropReadOnly, true)
	val := UndefValue()
	if p := vm.Heap[id].Props.Prop(key); p != nil && p.Flags&PropAccessor == 0 {
		val = p.Val
	}
	if desc.Value != nil {
		val = *desc.Value
	}
	vm.DefineFlags(id, key, val, flags)
}

// ---------------------------------------------------------------------------
// Calls and construction
// ---------------------------------------------------------------------------

// IsCallable reports whether v is a function.
func (vm *VM) IsCallable(v Value) bool {
	id, ok := v.AsObj()
	return ok && int(id) < len(vm.Heap) && vm.Heap[id].IsCallable()
}

// trivialBody reports whether a function body only returns undefined, so it runs without an interpreter.
func trivialBody(p *FuncProto) bool {
	if p == nil {
		return true
	}
	for _, op := range p.Code {
		if op != OpNop && op != OpReturn {
			return false
		}
	}
	return true
}

// callNative calls the native id with this, args, and new.target.
func (vm *VM) callNative(id ID, this Value, args []Value, newTarget *ID) (Value, error) {
	n := vm.Heap[id].Native
	if n == nil || n.Fn == nil {
		return UndefValue(), nil
	}
	return n.Fn(vm, NativeArgs{This: this, Args: args, NewTarget: newTarget})
}

// Call calls callee with this and args. Natives run directly; program functions run through CallHook (an
// interpreter), except bodies that only return undefined.
func (vm *VM) Call(callee Value, this Value, args []Value) (Value, error) {
	// Run through the interpreter's call hook when it is installed, else reject
	// non-functions and run natives directly.
	if vm.CallHook != nil {
		return vm.CallHook(vm, callee, this, args)
	}
	if !vm.IsCallable(callee) {
		return UndefValue(), ThrowValue(vm.TypeError(vm.DescribeValue(callee) + " is not a function"))
	}
	id := callee.Obj
	o := vm.Heap[id]
	if o.Kind == KindNative {
		return vm.callNative(id, this, args, nil)
	}
	if vm.ClassOf(callee) != ClassNone {
		return UndefValue(), ThrowValue(vm.ClassCallError(id))
	}
	if trivialBody(o.Closure.Proto) {
		return UndefValue(), nil
	}
	return UndefValue(), errNoInterpreter
}

// EnterClosure pushes the frame of closure id whose callee slot is at fpos with argc arguments above it.
// Frames run in the interpreter, which installs EnterClosureHook.
func (vm *VM) EnterClosure(id ID, fpos int, argc int) error {
	if vm.EnterClosureHook != nil {
		return vm.EnterClosureHook(vm, id, fpos, argc)
	}
	return errNoInterpreter
}

// replaceFrame pops the call frame at fpos and pushes its result.
func (vm *VM) replaceFrame(fpos int, v Value) {
	vm.Stack = vm.Stack[:fpos]
	vm.Push(v)
}

// frameArgs returns the argc arguments of the call frame at fpos.
func (vm *VM) frameArgs(fpos int, argc int) []Value {
	args := make([]Value, argc)
	for i := range args {
		args[i] = vm.Stack[fpos+2+i].Get()
	}
	return args
}

// CallOp executes a call instruction over [fn, this, args...] on top of the stack. A program function's
// frame is pushed (true); a native's result replaces the call (false).
func (vm *VM) CallOp(argc int) (bool, error) {
	// Hand the call to the interpreter's hook when it is installed.
	if vm.CallOpHook != nil {
		return vm.CallOpHook(vm, argc)
	}

	// Find the callee in its frame and reject values that are not functions.
	fpos := len(vm.Stack) - argc - 2
	fn := vm.Stack[fpos].Get()
	if !vm.IsCallable(fn) {
		vm.Stack = vm.Stack[:fpos]
		return false, ThrowValue(vm.TypeError(vm.DescribeValue(fn) + " is not a function"))
	}

	// Program closures push a frame, but classes cannot be called without new.
	if vm.Heap[fn.Obj].Kind == KindClosure {
		if vm.ClassOf(fn) != ClassNone {
			vm.Stack = vm.Stack[:fpos]
			return false, ThrowValue(vm.ClassCallError(fn.Obj))
		}
		if err := vm.EnterClosure(fn.Obj, fpos, argc); err != nil {
			return false, err
		}
		return true, nil
	}

	// Natives run now and their result replaces the call frame.
	v, err := vm.callNative(fn.Obj, vm.Stack[fpos+1].Get(), vm.frameArgs(fpos, argc), nil)
	if err != nil {
		vm.Stack = vm.Stack[:fpos]
		return false, err
	}
	vm.replaceFrame(fpos, v)
	return false, nil
}

// ConstructOp executes new over [ctor, receiver, args...] on top of the stack, with vm.NewTarget (or the
// constructor itself) as new.target. A class's frame is pushed (true); a native's result replaces it (false).
func (vm *VM) ConstructOp(argc int) (bool, error) {
	// Find the constructor in its frame and reject values that are not objects.
	fpos := len(vm.Stack) - argc - 2
	ctor := vm.Stack[fpos].Get()
	id, ok := ctor.AsObj()
	if !ok || int(id) >= len(vm.Heap) {
		vm.Stack = vm.Stack[:fpos]
		return false, ThrowValue(vm.TypeError(vm.DescribeValue(ctor) + " is not a constructor"))
	}
	newTarget := id
	if vm.NewTarget != nil {
		newTarget = *vm.NewTarget
	}

	// Natives construct directly; program constructors push their frame.
	o := vm.Heap[id]
	switch {
	case o.Kind == KindNative && o.Native != nil && o.Native.Ctor:
		v, err := vm.callNative(id, UndefValue(), vm.frameArgs(fpos, argc), &newTarget)
		if err != nil {
			vm.Stack = vm.Stack[:fpos]
			return false, err
		}
		vm.replaceFrame(fpos, v)
		return false, nil
	case o.Kind == KindClosure && o.Closure != nil && o.Closure.Proto != nil && !o.Closure.Proto.IsArrow &&
		!o.Closure.Proto.IsAsync && !o.Closure.Proto.IsGenerator:
		if err := vm.ConstructClass(id, newTarget, fpos, argc); err != nil {
			return false, err
		}
		return true, nil
	default:
		vm.Stack = vm.Stack[:fpos]
		return false, ThrowValue(vm.TypeError(vm.DescribeValue(ctor) + " is not a constructor"))
	}
}

// isASCIIString reports whether s holds only ASCII bytes.
func isASCIIString(s string) bool {
	for i := range len(s) {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}
