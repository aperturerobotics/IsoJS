package vm

import (
	"fmt"
	"math"
	"slices"
)

// class.go ports psychoscript's class runtime (classes.rs). A class is its
// constructor: a closure whose FuncProto.IsCtor is set, with a fixed
// prototype. Its methods carry their home object in ClosureData.Home, which
// super.x reads from, and an arrow made in a method takes its home with it.
// Instance fields are a function of their own (ClosureData.Fields) that
// defines them on this: constructClass runs it before a base constructor's
// body, and OpSuperCall right after super() returns in a derived one. A
// derived constructor receives its new target as this; its prologue moves the
// target into a local and leaves this uninitialized until super() binds it.

// thisBeforeSuper is the ReferenceError of reading this, or returning without
// an object, before super() in a derived constructor.
const thisBeforeSuper = "Must call super constructor in derived class before accessing 'this' or returning from derived constructor"

// Flags of OpDefineMethod. MethodClass marks a class element, which reads the
// other flags as psychoscript's define_method does; without it the method is
// an object literal's, defined on the object below as an ordinary property.
const (
	// MethodStatic defines the element on the constructor, not the prototype.
	MethodStatic uint8 = 1 << 0
	// MethodComputed takes the key from the stack below the function.
	MethodComputed uint8 = 1 << 1
	// MethodGetter defines the getter half of an accessor.
	MethodGetter uint8 = 1 << 2
	// MethodSetter defines the setter half of an accessor.
	MethodSetter uint8 = 1 << 3
	// MethodClass marks a class element.
	MethodClass uint8 = 1 << 4
)

// Flags of OpGetSuper and OpPutSuper.
const (
	// SuperKeep pushes this after the value read, as the receiver of a call.
	SuperKeep uint8 = 1 << 0
	// SuperComputed takes the key from the stack.
	SuperComputed uint8 = 1 << 1
)

// Flags of OpGetProp.
const (
	// GetPropUpdate marks the read of a member an assignment or update then
	// writes: a primitive base is checked as written before it is read, as
	// psychoscript's GetPropW checks it.
	GetPropUpdate uint8 = 1 << 0
)

// tdzError is the ReferenceError of reading binding name in its temporal dead
// zone; a derived constructor's this binding names thisBeforeSuper instead.
// An op the compiler did not name carries a symbol atom, which no binding
// has.
func (v *Vm) tdzError(name Atom) Value {
	switch {
	case IsSymbolAtom(name):
		return v.ReferenceError("Cannot access variable before initialization.")
	case v.Atoms.Text(name) == "this":
		return v.ReferenceError(thisBeforeSuper)
	}
	return v.ReferenceError(fmt.Sprintf("Cannot access '%s' before initialization.", v.Atoms.Text(name)))
}

// isClass reports whether val is a class constructor.
func (v *Vm) isClass(val Value) bool {
	if val.Kind != KindObj {
		return false
	}
	o := v.Heap.Get(val.Obj())
	return o.Kind == ObjClosure && o.Closure() != nil && o.Closure().Proto != nil && o.Closure().Proto.IsCtor
}

// isErrorCtor reports whether id is an Error type's constructor: a native
// constructor whose prototype is Error.prototype or inherits from it.
func (v *Vm) isErrorCtor(id Id) bool {
	// Find the native constructor's prototype, then walk its chain.
	o := v.Heap.Get(id)
	if o.Kind != ObjNative || o.Flags&FlagConstructor == 0 {
		return false
	}
	p, ok := o.Props.Get(v.Names.Prototype)
	if !ok || p.IsAccessor() || p.Value.Kind != KindObj {
		return false
	}
	for cur := p.Value.Obj(); cur != NoID; cur = v.Heap.Get(cur).Proto {
		if cur == v.Realm.ErrorProto {
			return true
		}
	}
	return false
}

// funcName is the text of function id's name for an error message, as
// psychoscript's class_call_error and class_parent read it: peek's value (a
// program getter reads as undefined), and a value that is not a string
// through ToString, which may call the value's own conversion methods; a
// conversion that throws gives "".
func (v *Vm) funcName(id Id) string {
	// A string name is the text; anything else converts quietly.
	n := v.peek(id, v.Names.Name)
	if n.Kind == KindStr {
		return v.Text(n.Str())
	}
	s, err := v.ToString(n)
	if err != nil {
		return ""
	}
	return s
}

// classCallError is the TypeError of calling class constructor id without new.
func (v *Vm) classCallError(id Id) Value {
	return v.TypeError(fmt.Sprintf("Class constructor %s cannot be invoked without 'new'", v.funcName(id)))
}

// construct is new f(...args), with f as the new target.
func (v *Vm) construct(f Value, args []Value) Res {
	if !v.IsConstructor(f) {
		return ErrRes(v.notAConstructor(f))
	}
	return v.constructFor(f, f.Obj(), args)
}

// constructFor constructs f, which must be a constructor, for new target nt: a
// class runs through constructClass, a function runs on an instance of nt, and
// a native constructor allocates its own instance from the uninitialized
// receiver that marks a construct call.
func (v *Vm) constructFor(f Value, nt Id, args []Value) Res {
	// A Proxy's trap makes the object, or its target does.
	if pd := v.Heap.Get(f.Obj()).Proxy(); pd != nil {
		r, ok := v.proxyTrap(pd, v.Atoms.Intern("construct"), ObjValue(v.NewArrayCopy(args)), ObjValue(nt))
		switch {
		case !ok:
			return v.constructFor(ObjValue(pd.Target), nt, args)
		case !r.IsErr && r.Value.Kind != KindObj:
			return ErrRes(v.TypeError("proxy [[Construct]] must return an object"))
		}
		return r
	}

	// A bound function passes its target on, which stands in for it as the
	// new target too.
	if bd := v.Heap.Get(f.Obj()).Bound(); bd != nil {
		if nt == f.Obj() {
			nt = bd.Target.Obj()
		}
		return v.constructFor(bd.Target, nt, append(slices.Clone(bd.Args), args...))
	}

	// A closure runs on an instance, and a native makes its own.
	if v.Heap.Get(f.Obj()).Kind == ObjClosure {
		r := v.constructClass(f.Obj(), nt, args)
		if nt == f.Obj() && v.isClass(f) && !r.IsErr && r.Value.Kind == KindObj {
			v.noteInstProps(nt, r.Value.Obj())
		}
		return r
	}
	return v.constructNative(f.Obj(), nt, args)
}

// constructNative constructs native constructor id for new target nt. The
// native gives the instance its own prototype, and another target's replaces
// that when it has one.
func (v *Vm) constructNative(id, nt Id, args []Value) Res {
	// Object gives back an object it is passed, and Iterator refuses new, but
	// for another target both make an ordinary object.
	if nt != id {
		p, ok := v.Heap.Get(id).Props.Get(v.Names.Prototype)
		if ok && !p.IsAccessor() && (p.Value == ObjValue(v.Realm.ObjectProto) || v.isIteratorCtor(id)) {
			proto, errVal := v.targetProto(nt, p.Value.Obj())
			if errVal != nil {
				return ErrRes(*errVal)
			}
			inst, _ := v.newObject(proto, ObjOrdinary)
			return Ok(ObjValue(inst))
		}
	}

	// Make the instance, which only a new target of its own keeps as it is. A
	// Proxy has no prototype.
	r := v.callNativeUncounted(v.Heap.Get(id).Native(), id, UninitValue(), args)
	if nt == id || r.IsErr || r.Value.Kind != KindObj || v.isProxy(r.Value) {
		return r
	}
	defer v.releaseLocals(v.holdLocals())
	inst := v.Heap.Get(r.Value.Obj())
	proto, errVal := v.targetProto(nt, inst.Proto)
	if errVal != nil {
		return ErrRes(*errVal)
	}
	v.Heap.Get(r.Value.Obj()).Proto = proto
	return r
}

// targetProto returns new target nt's prototype property, or fallback when it
// is not an object, or what reading it threw.
func (v *Vm) targetProto(nt, fallback Id) (Id, *Value) {
	r := v.getProp(nt, v.Names.Prototype, ObjValue(nt))
	switch {
	case r.IsErr:
		// Only a throw may move to the heap, not every construct's result.
		thrown := r.Err
		return NoID, &thrown
	case r.Value.Kind == KindObj:
		return r.Value.Obj(), nil
	}
	return fallback, nil
}

// giveTarget stores nt where the constructor whose frame was just pushed
// reads new.target, if it does.
func (v *Vm) giveTarget(nt Id) {
	f := v.Frames[len(v.Frames)-1]
	if op := &f.Func.Code[0]; op.Code == OpNewTarget {
		v.Stack[f.Base+2+int(op.A)] = ObjValue(nt)
		f.PC = 1
	}
}

// constructClass is new C(...) for class or function ctor with new target nt,
// or the parent's half of super(...). A base class or a function runs on a fresh instance of
// nt.prototype with its fields defined first, and gives that instance unless
// its body returns an object. A derived class receives nt as this and gives
// what OpCtorReturn decides.
func (v *Vm) constructClass(ctor, nt Id, args []Value) Res {
	// A derived class binds its own this through super().
	if v.Heap.Get(ctor).Closure().Proto.IsDerived {
		return v.runClosure(ObjValue(ctor), ctor, ObjValue(nt), args, nt)
	}

	// Allocate the instance and define the class's fields on it.
	inst, errVal := v.newInstance(nt)
	if errVal != nil {
		return ErrRes(*errVal)
	}
	if r := v.initFields(ctor, inst); r.IsErr {
		return r
	}

	// Run the body; only an object it returns replaces the instance.
	r := v.runClosure(ObjValue(ctor), ctor, inst, args, nt)
	if r.IsErr || r.Value.Kind == KindObj {
		return r
	}
	return Ok(inst)
}

// newInstance allocates an ordinary object inheriting from new target nt's
// prototype, with the property slots nt's instances have needed reserved, or
// returns what reading the prototype threw.
func (v *Vm) newInstance(nt Id) (Value, *Value) {
	// Allocate the instance of the new target's prototype.
	protoID, errVal := v.targetProto(nt, v.Realm.ObjectProto)
	if errVal != nil {
		return Value{}, errVal
	}
	instID, obj := v.newObject(protoID, ObjOrdinary)

	// Reserve the property slots the new target's instances have needed.
	if cl := v.Heap.Get(nt).Closure(); cl != nil && cap(obj.Props.List) < int(cl.Proto.InstProps) {
		obj.Props.List = v.Heap.literalProps(int(cl.Proto.InstProps))
	}
	return ObjValue(instID), nil
}

// pushConstructFrame runs class id for new target nt as a frame of the
// running loop rather than a nested run, with its argc arguments above it at
// fpos. It puts the receiver below the arguments, a fresh instance of nt
// with id's fields defined for a base class and nt itself for a derived one,
// and gives the frame kind, FrameKindConstruct for OpNew or FrameKindSuper
// for super(), so its return gives the instance.
func (v *Vm) pushConstructFrame(id, nt Id, fpos, argc int, kind FrameKindTag) execStatus {
	// Open the receiver slot below the arguments; until it is filled it
	// holds the new target.
	v.reserve()
	copy(v.Stack[fpos+2:], v.Stack[fpos+1:len(v.Stack)-1])
	v.Stack[fpos+1] = ObjValue(nt)

	// A base class gets its instance, which the stack slot keeps reachable
	// while the field initializer runs. A throw here or from the push below
	// leaves the stack to throwOp, which cuts it to the catching handler's
	// height or each unwound frame's base.
	if !v.Heap.Get(id).Closure().Proto.IsDerived {
		inst, errVal := v.newInstance(nt)
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		v.Stack[fpos+1] = inst
		if r := v.initFields(id, inst); r.IsErr {
			return v.throwOp(r.Err)
		}
	}

	// Push the constructor's frame.
	if thrown, failed := v.pushClosureFrame(id, fpos, argc, false, true); failed {
		return v.throwOp(thrown)
	}
	v.Frames[len(v.Frames)-1].Kind.Tag = kind
	v.giveTarget(nt)
	return execContinue
}

// constructed is what construct or super frame f gives when its body
// returns val: an object val, or else the instance in f's this slot. A
// derived constructor's OpCtorReturn has already chosen between them. For
// new, the new target's size hint learns the result; super()'s parent is
// no new target.
func (v *Vm) constructed(f *Frame, val Value) Value {
	// Take the instance unless the body returned an object.
	if val.Kind != KindObj {
		val = v.Stack[f.Base+1]
	}
	if f.Kind.Tag == FrameKindConstruct {
		v.noteInstProps(v.Stack[f.Base].Obj(), val.Obj())
	}
	return val
}

// maxInstProps caps FuncProto.InstProps, so an instance that grew far past
// its siblings, or an object a constructor body returned in its place,
// reserves at most a slab carve in later instances.
const maxInstProps = propSlabLen / 4

// noteInstProps raises class ctor's InstProps to the own property count of
// inst, the object constructing ctor as the new target gave.
func (v *Vm) noteInstProps(ctor, inst Id) {
	// Keep the largest count seen, up to the cap.
	fp := v.Heap.Get(ctor).Closure().Proto
	if n := len(v.Heap.Get(inst).Props.List); n > int(fp.InstProps) && n <= maxInstProps {
		fp.InstProps = uint32(n)
	}
}

// initFields runs class ctor's instance-field initializer on this.
func (v *Vm) initFields(ctor Id, this Value) Res {
	fields := v.Heap.Get(ctor).Closure().Fields
	if fields.Kind != KindObj {
		return Ok(UndefValue())
	}
	return v.Call(fields, this, nil)
}

// defineClass is OpClass: [parent?, ctor] -> [ctor, proto]. The constructor
// gets a fixed prototype inheriting from the parent's, and with a parent it
// inherits from the parent itself. A class may extend another class, an
// Error type or standard JavaScript's Iterator, any other constructor when
// AllowFunctionConstructors is set, and null in standard JavaScript.
func (v *Vm) defineClass(derived bool) (Value, bool) {
	// Pop the constructor and check the parent psychoscript accepts.
	ctorVal := v.pop()
	parent := NoID
	protoOfProto := v.Realm.ObjectProto
	if derived {
		pv := v.pop()
		switch {
		case pv.Kind == KindNull && v.Standard():
			protoOfProto = NoID
		case pv.Kind == KindNull:
			return v.TypeError("Classes extending null are not supported."), false
		case pv.Kind == KindObj && (v.isClass(pv) || v.isErrorCtor(pv.Obj()) || v.isIteratorCtor(pv.Obj())):
			parent = pv.Obj()
		case v.Limits.AllowFunctionConstructors && v.IsConstructor(pv):
			parent = pv.Obj()
		case pv.Kind == KindObj && v.Heap.Get(pv.Obj()).Kind == ObjNative && v.IsConstructor(pv):
			return v.TypeError(fmt.Sprintf("Extending the built-in %s is not supported. Only classes and Error types can be extended.", v.funcName(pv.Obj()))), false
		default:
			return v.TypeError(fmt.Sprintf("Class extends value %s is not a constructor or null.", v.DescribeValue(pv))), false
		}
	}

	// Link the prototype chains: the new prototype inherits from the
	// parent's, and the constructor from the parent.
	if parent != NoID {
		p := v.getProp(parent, v.Names.Prototype, ObjValue(parent))
		switch {
		case p.IsErr:
			return p.Err, false
		case p.Value.Kind == KindObj:
			protoOfProto = p.Value.Obj()
		case p.Value.Kind == KindNull:
			protoOfProto = NoID
		default:
			return v.TypeError("Class extends value does not have valid prototype property " + v.DescribeValue(p.Value)), false
		}
	}
	proto := v.Alloc(NewObj(protoOfProto, ObjOrdinary))
	ctor := ctorVal.Obj()
	if parent != NoID {
		v.Heap.Get(ctor).Proto = parent
	}

	// Give the constructor its home and the two its fixed links.
	v.Heap.Get(ctor).Closure().Home = proto
	v.defineOwn(ctor, v.Names.Prototype, ObjValue(proto), 0)
	v.defineOwn(proto, v.Names.Constructor, ctorVal, PropHidden)
	v.push(ctorVal)
	v.push(ObjValue(proto))
	return UndefValue(), true
}

// keyShown is key as a function name: "[Symbol.iterator]" for a symbol.
func (v *Vm) keyShown(key Atom) string {
	if v.IsSymbolKey(key) {
		return "[" + v.Atoms.Text(key) + "]"
	}
	return v.Atoms.Text(key)
}

// defineClassMethod is OpDefineMethod with MethodClass: [ctor, proto, (key),
// fn] -> [ctor, proto]. The method's home is the constructor for a static
// element and the prototype otherwise; it is named by its key and defined
// hidden, or as one half of a hidden accessor.
func (v *Vm) defineClassMethod(key Atom, flags uint8) (Value, bool) {
	// Pop the method and its key, and set its home.
	fn := v.pop()
	if flags&MethodComputed != 0 {
		a, errVal := v.propKey(v.pop())
		if errVal != nil {
			return *errVal, false
		}
		key = a
	}
	at := len(v.Stack) - 1
	if flags&MethodStatic != 0 {
		at--
	}
	home := v.Stack[at]
	if home.Kind != KindObj || fn.Kind != KindObj {
		return UndefValue(), true
	}
	if cl := v.Heap.Get(fn.Obj()).Closure(); cl != nil {
		cl.Home = home.Obj()
	}
	if key == v.Names.Prototype && v.isClass(home) {
		return v.TypeError("Classes may not have a static property named 'prototype'."), false
	}

	// Name the method and define it, or the accessor half it is.
	shown := v.keyShown(key)
	if flags&(MethodGetter|MethodSetter) == 0 {
		v.defineOwn(fn.Obj(), v.Names.Name, v.StrVal(shown), PropConfigurable)
		v.defineOwn(home.Obj(), key, fn, PropHidden)
		return UndefValue(), true
	}
	half := AccessorClass
	prefix := "get "
	if flags&MethodSetter != 0 {
		half |= AccessorSetter
		prefix = "set "
	}
	v.defineOwn(fn.Obj(), v.Names.Name, v.StrVal(prefix+shown), PropConfigurable)
	v.defineAccessorHalf(home.Obj(), key, fn, half)
	return UndefValue(), true
}

// setFields is OpSetFields: [ctor, proto, fn] -> [ctor, proto]. fn becomes
// the class's instance-field initializer, with the prototype as its home.
func (v *Vm) setFields() {
	// Record fn on the constructor below the prototype.
	fn := v.pop()
	n := len(v.Stack)
	ctor, proto := v.Stack[n-2], v.Stack[n-1]
	if fn.Kind != KindObj || ctor.Kind != KindObj || proto.Kind != KindObj {
		return
	}
	if cl := v.Heap.Get(fn.Obj()).Closure(); cl != nil {
		cl.Home = proto.Obj()
	}
	if cl := v.Heap.Get(ctor.Obj()).Closure(); cl != nil {
		cl.Fields = fn
	}
}

// initStatic is OpInitStatic: [ctor, fn] -> [result], fn called on the
// constructor, which is also its home.
func (v *Vm) initStatic() (Value, bool) {
	// Run fn with the constructor as this and home.
	fn := v.pop()
	ctor := v.pop()
	if fn.Kind == KindObj && ctor.Kind == KindObj {
		if cl := v.Heap.Get(fn.Obj()).Closure(); cl != nil {
			cl.Home = ctor.Obj()
		}
	}
	r := v.Call(fn, ctor, nil)
	if r.IsErr {
		return r.Err, false
	}
	v.push(r.Value)
	return UndefValue(), true
}

// superArgc returns the argument count of super call op: its A operand, or
// the count a spread call leaves on top of its arguments, which it pops.
func (v *Vm) superArgc(op *Op) int {
	if op.A == math.MaxUint32 {
		return int(v.pop().Num)
	}
	return int(op.A)
}

// superCall is OpSuperCall in derived constructor frame f: it pops A
// arguments, or a count and that many when A is MaxUint32, constructs the
// running constructor's parent for the new target in local B, binds the
// instance as this, defines the class's fields on it and pushes it. A class parent runs
// as a FrameKindSuper frame of the loop, and superDone binds its result when
// it returns; any other parent runs nested here.
func (v *Vm) superCall(f *Frame, op *Op) execStatus {
	// Find the new target and the parent.
	nt := v.Stack[f.Base+2+int(op.B)]
	callee := v.Stack[f.Base]
	parent := v.Heap.Get(callee.Obj()).Proto

	// A class parent gets its frame at the arguments: the parent goes in a
	// slot opened below them.
	if parent != NoID && nt.Kind == KindObj && v.isClass(ObjValue(parent)) {
		argc := v.superArgc(op)
		fpos := len(v.Stack) - argc
		v.reserve()
		copy(v.Stack[fpos+1:], v.Stack[fpos:len(v.Stack)-1])
		v.Stack[fpos] = ObjValue(parent)
		return v.pushConstructFrame(parent, nt.Obj(), fpos, argc, FrameKindSuper)
	}

	// Pop the arguments for a nested run.
	argc := v.superArgc(op)
	n := len(v.Stack) - argc
	args := append([]Value(nil), v.Stack[n:]...)
	v.Stack = v.Stack[:n]

	// An Error type, standard JavaScript's Iterator or, when
	// AllowFunctionConstructors is set, any constructor makes the instance for
	// the new target; any other parent is refused.
	if parent == NoID || nt.Kind != KindObj ||
		!v.isErrorCtor(parent) && !v.isIteratorCtor(parent) && !(v.Limits.AllowFunctionConstructors && v.IsConstructor(ObjValue(parent))) {
		pv := NullValue()
		if parent != NoID {
			pv = ObjValue(parent)
		}
		return v.throwOp(v.TypeError(fmt.Sprintf("Super constructor %s of anonymous class is not a constructor", v.DescribeValue(pv))))
	}

	// Make the instance.
	r := v.constructFor(ObjValue(parent), nt.Obj(), args)
	if r.IsErr {
		return v.throwOp(r.Err)
	}
	v.push(r.Value)
	return v.superDone()
}

// isIteratorCtor reports whether id is the Iterator constructor of a session
// with standard JavaScript's globals.
func (v *Vm) isIteratorCtor(id Id) bool {
	if !v.Standard() || id == NoID {
		return false
	}
	o := v.Heap.Get(id)
	if o.Kind != ObjNative || o.Flags&FlagConstructor == 0 {
		return false
	}
	p, ok := o.Props.Get(v.Names.Prototype)
	return ok && !p.IsAccessor() && p.Value.Kind == KindObj && p.Value.Obj() == v.Realm.IterProto
}

// superDone finishes super() in the derived constructor frame on top, with
// the parent's instance on the stack top, which stays as super()'s value: it
// binds the instance as this once and defines the class's own fields on it.
func (v *Vm) superDone() execStatus {
	// Bind this once.
	f := v.Frames[len(v.Frames)-1]
	inst := v.top()
	if v.Stack[f.Base+1].Kind != KindUninit {
		return v.throwOp(v.ReferenceError("Super constructor may only be called once"))
	}
	v.Stack[f.Base+1] = inst

	// Define the class's own fields on it.
	if r := v.initFields(v.Stack[f.Base].Obj(), inst); r.IsErr {
		return v.throwOp(r.Err)
	}
	return execContinue
}

// ctorReturn is OpCtorReturn in derived constructor frame f: [v] -> the
// constructor's result. An object is returned as is; undefined gives this,
// which super() must have bound; anything else is refused.
func (v *Vm) ctorReturn(f *Frame) (Value, bool) {
	// Accept an object, or undefined once this is bound.
	ret := v.pop()
	if ret.Kind == KindObj {
		return ret, true
	}
	if ret.Kind != KindUndef {
		return v.TypeError("Derived constructors may only return object or undefined"), false
	}
	this := v.Stack[f.Base+1]
	if this.Kind == KindUninit {
		return v.ReferenceError(thisBeforeSuper), false
	}
	return this, true
}

// homeOf returns the home object of the closure running in frame f, or
// undefined.
func (v *Vm) homeOf(f *Frame) Value {
	if c := v.Stack[f.Base]; c.Kind == KindObj {
		if cl := v.Heap.Get(c.Obj()).Closure(); cl != nil && cl.Home != NoID {
			return ObjValue(cl.Home)
		}
	}
	return UndefValue()
}

// superBase is the object super.x reads from: the home object's prototype.
func (v *Vm) superBase(home Value) (Id, *Value) {
	if home.Kind == KindObj {
		if p := v.Heap.Get(home.Obj()).Proto; p != NoID {
			return p, nil
		}
	}
	e := v.TypeError("Cannot use 'super' here: the home object has no prototype.")
	return NoID, &e
}

// superKey pops the key of a super member when flags mark it computed.
func (v *Vm) superKey(key Atom, flags uint8) (Atom, *Value) {
	if flags&SuperComputed == 0 {
		return key, nil
	}
	return v.propKey(v.pop())
}

// getSuper is OpGetSuper: [home, this, (key)] -> [value, (this)]. The read
// starts at the home object's prototype, and a getter runs on this.
func (v *Vm) getSuper(key Atom, flags uint8) (Value, bool) {
	// Pop the key, this and the home object.
	key, errVal := v.superKey(key, flags)
	if errVal != nil {
		return *errVal, false
	}
	this := v.pop()
	base, errVal := v.superBase(v.pop())
	if errVal != nil {
		return *errVal, false
	}

	// Read from the home's prototype with this as the receiver.
	v.superRead, v.superReadBase = true, base
	r := v.getProp(base, key, this)
	v.superRead = false
	if r.IsErr {
		return r.Err, false
	}
	v.push(r.Value)
	if flags&SuperKeep != 0 {
		v.push(this)
	}
	return UndefValue(), true
}

// putSuper is OpPutSuper: [home, this, (key), val] -> [val]. A setter found
// from the home object's prototype runs on this; otherwise the write goes to
// this as an assignment.
func (v *Vm) putSuper(key Atom, flags uint8) (Value, bool) {
	// Pop the value, the key, this and the home object.
	val := v.pop()
	key, errVal := v.superKey(key, flags)
	if errVal != nil {
		return *errVal, false
	}
	this := v.pop()
	base, errVal := v.superBase(v.pop())
	if errVal != nil {
		return *errVal, false
	}

	// The first property found for key on the chain decides an accessor write.
	for cur := base; cur != NoID; cur = v.Heap.Get(cur).Proto {
		p, ok := v.Heap.Get(cur).Props.Get(key)
		if !ok {
			continue
		}
		if p.IsAccessor() {
			s, ok := callableHalf(v.Heap.Setter(p))
			if !ok {
				return v.TypeError(fmt.Sprintf("Cannot set property %s, which has only a getter.", v.Atoms.Text(key))), false
			}
			if fn := v.Heap.Get(s.Obj()); fn.Flags&FlagRestricted != 0 {
				return v.restrictedSuperWrite(fn.Native(), this), false
			}
			if r := v.Call(s, this, []Value{val}); r.IsErr {
				return r.Err, false
			}
			v.push(val)
			return UndefValue(), true
		}
		break
	}

	// A data write lands on this.
	if this.Kind != KindObj {
		return v.TypeError(fmt.Sprintf("Cannot set property %s of %s.", v.Atoms.Text(key), v.DescribeValue(this))), false
	}
	if r := v.setProp(this.Obj(), key, val); r.IsErr {
		return r.Err, false
	}
	v.push(val)
	return UndefValue(), true
}

// restrictedSuperWrite is the error of a super write whose setter is a half
// of Function.prototype's caller or arguments. psychoscript sends it to
// companion_set, which always fails for such a half: the half's data is
// undefined, so its owner is heap id 0, Object.prototype, and the message
// names that owner's constructor and the key after the half's "get " or
// "set " prefix (accessors.rs 948-998).
func (v *Vm) restrictedSuperWrite(half *NativeData, this Value) Value {
	// Name the owner by its constructor's name, read without getters.
	ctor := ""
	if c := v.dataProp(v.Realm.ObjectProto, v.Names.Constructor); c.Kind == KindObj {
		if n := v.dataProp(c.Obj(), v.Names.Name); n.Kind == KindStr {
			ctor = v.Text(n.Str())
		}
	}

	// The key is the half's own name after its "get " or "set " prefix.
	key := ""
	if half != nil && len(half.Name) > 4 {
		key = half.Name[4:]
	}
	return v.TypeError(ctor + ".prototype." + key + " called on incompatible receiver " + v.DescribeValue(this) + ".")
}

// defineField defines class field key on object id as an own enumerable,
// writable, configurable data property, as CreateDataPropertyOrThrow does:
// a non-configurable own property of that key, or a non-extensible object
// without one, refuses it with psychoscript's TypeError.
func (v *Vm) defineField(id Id, key Atom, val Value) (Value, bool) {
	// Refuse a non-configurable existing key or a new key on a sealed object.
	cur, exists := v.ExposeOwnSlot(id, key)
	if exists && !cur.Configurable || !exists && v.Heap.Get(id).Flags&FlagNonExtensible != 0 {
		return v.TypeError(fmt.Sprintf("Cannot define property %s.", v.Atoms.Text(key))), false
	}

	// A new key on an ordinary instance follows the shared shape tree, so
	// instances of one class share inline cache entries.
	if !exists && v.Heap.Get(id).Kind == ObjOrdinary {
		v.DefineLiteral(id, key, val)
		return UndefValue(), true
	}
	v.defineOwn(id, key, val, PropDefault)
	return UndefValue(), true
}
