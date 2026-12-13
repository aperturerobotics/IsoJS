package run

import (
	"strings"
	"testing"
)

func newClassCtor(vm *VM, name string, classFlag uint8) ID {
	fp := vm.Realm.FunctionProto
	proto := &FuncProto{
		Name:  vm.Atoms.Intern(name),
		Class: classFlag,
	}
	id := vm.Alloc(&Obj{
		Proto: &fp,
		Kind:  KindClosure,
		Closure: &Closure{
			Proto:  proto,
			This:   UndefValue(),
			Home:   UndefValue(),
			Fields: UndefValue(),
		},
	})
	if name != "" {
		vm.DefineFlags(id, vm.Names.Name, vm.StrVal(name), 0)
	}
	return id
}

func newPlainClosure(vm *VM, name string) ID {
	return newClassCtor(vm, name, ClassNone)
}

func TestClassOpAndInheritance(t *testing.T) {
	vm := NewVM(nil, Limits{}, nil)

	// Build base class A.
	baseCtor := newClassCtor(vm, "A", ClassBase)
	vm.Push(ObjValue(baseCtor))
	if err := vm.ClassOp(false); err != nil {
		t.Fatalf("base ClassOp failed: %v", err)
	}
	baseProto, ok := vm.Pop().AsObj()
	if !ok {
		t.Fatalf("expected base prototype on stack")
	}
	gotBaseCtor, _ := vm.Pop().AsObj()
	if gotBaseCtor != baseCtor {
		t.Fatalf("expected base ctor %d, got %d", baseCtor, gotBaseCtor)
	}
	if vm.ClassOf(ObjValue(baseCtor)) != ClassBase {
		t.Fatalf("expected ClassBase")
	}
	if vm.ClassShown(baseCtor) != "[class A]" {
		t.Fatalf("unexpected ClassShown: %s", vm.ClassShown(baseCtor))
	}

	// Build derived class B extends A.
	derivedCtor := newClassCtor(vm, "B", ClassDerived)
	vm.Push(ObjValue(baseCtor))
	vm.Push(ObjValue(derivedCtor))
	if err := vm.ClassOp(true); err != nil {
		t.Fatalf("derived ClassOp failed: %v", err)
	}
	derivedProto, _ := vm.Pop().AsObj()
	vm.Pop()
	if vm.Heap[derivedProto].Proto == nil || *vm.Heap[derivedProto].Proto != baseProto {
		t.Fatalf("derived prototype should inherit from base prototype")
	}
	if vm.ClassShown(derivedCtor) != "[class B extends A]" {
		t.Fatalf("unexpected derived ClassShown: %s", vm.ClassShown(derivedCtor))
	}

	// Verify instance class name resolution.
	inst := vm.Alloc(NewObj(&derivedProto, KindOrdinary))
	if cname, ok := vm.InstanceClassName(inst); !ok || cname != "B" {
		t.Fatalf("expected instance class name B, got (%q, %v)", cname, ok)
	}

	// Verify ClassCallError message.
	errVal := vm.ClassCallError(baseCtor)
	errID, _ := errVal.AsObj()
	if got := vm.ErrorToString(errID); !strings.Contains(got, "Class constructor A cannot be invoked without 'new'") {
		t.Fatalf("unexpected ClassCallError: %s", got)
	}
}

func TestClassExtendsValidation(t *testing.T) {
	vm := NewVM(nil, Limits{}, nil)

	// Extending null is rejected.
	c1 := newClassCtor(vm, "BadNull", ClassDerived)
	vm.Push(NullValue())
	vm.Push(ObjValue(c1))
	if err := vm.ClassOp(true); err == nil {
		t.Fatalf("expected error extending null")
	}

	// Extending a non-Error built-in constructor is rejected.
	fp := vm.Realm.FunctionProto
	arrayCtor := vm.Alloc(&Obj{
		Proto:  &fp,
		Kind:   KindNative,
		Native: &NativeData{Name: "Array", Ctor: true},
	})
	vm.DefineFlags(arrayCtor, vm.Names.Name, vm.StrVal("Array"), 0)
	c2 := newClassCtor(vm, "BadArray", ClassDerived)
	vm.Push(ObjValue(arrayCtor))
	vm.Push(ObjValue(c2))
	err := vm.ClassOp(true)
	if err == nil {
		t.Fatalf("expected error extending built-in Array")
	}
	ev, _ := UnwrapVMError(err)
	eid, _ := ev.AsObj()
	if msg := vm.ErrorToString(eid); !strings.Contains(msg, "Extending the built-in Array is not supported") {
		t.Fatalf("unexpected error: %s", msg)
	}

	// Extending a primitive is rejected.
	c3 := newClassCtor(vm, "BadNum", ClassDerived)
	vm.Push(NumValue(42))
	vm.Push(ObjValue(c3))
	if err := vm.ClassOp(true); err == nil {
		t.Fatalf("expected error extending number")
	}

	// Extending Error constructor is allowed.
	var errCtor ID
	for id := range vm.Realm.ErrorCtors {
		errCtor = id
		break
	}
	c4 := newClassCtor(vm, "MyError", ClassDerived)
	vm.Push(ObjValue(errCtor))
	vm.Push(ObjValue(c4))
	if err := vm.ClassOp(true); err != nil {
		t.Fatalf("extending Error should succeed, got %v", err)
	}
}

func TestConstructClassAndSuperCall(t *testing.T) {
	vm := NewVM(nil, Limits{}, nil)
	baseCtor := newClassCtor(vm, "Base", ClassBase)
	vm.Push(ObjValue(baseCtor))
	_ = vm.ClassOp(false)
	baseProto, _ := vm.Pop().AsObj()
	vm.Pop()

	derivedCtor := newClassCtor(vm, "Sub", ClassDerived)
	vm.Push(ObjValue(baseCtor))
	vm.Push(ObjValue(derivedCtor))
	_ = vm.ClassOp(true)
	subProto, _ := vm.Pop().AsObj()
	vm.Pop()

	var enteredCtor ID
	var enteredThis Value
	var enteredArgc int
	vm.EnterClosureHook = func(vm *VM, ctor ID, fpos int, argc int) error {
		enteredCtor = ctor
		enteredThis = vm.Stack[fpos+1].Get()
		enteredArgc = argc
		return nil
	}

	// Base class construction creates an instance of newTarget.prototype.
	fpos := len(vm.Stack)
	vm.Push(UndefValue())
	vm.Push(UndefValue())
	if err := vm.ConstructClass(baseCtor, derivedCtor, fpos, 0); err != nil {
		t.Fatalf("ConstructClass failed: %v", err)
	}
	if enteredCtor != baseCtor {
		t.Fatalf("expected enteredCtor %d, got %d", baseCtor, enteredCtor)
	}
	instID, ok := enteredThis.AsObj()
	if !ok || *vm.Heap[instID].Proto != subProto {
		t.Fatalf("expected instance with subProto %d (baseProto=%d)", subProto, baseProto)
	}

	// Derived class construction passes newTarget as receiver.
	if err := vm.ConstructClass(derivedCtor, derivedCtor, fpos, 0); err != nil {
		t.Fatalf("derived ConstructClass failed: %v", err)
	}
	if gotID, _ := enteredThis.AsObj(); gotID != derivedCtor {
		t.Fatalf("expected derived receiver to be newTarget %d, got %d", derivedCtor, gotID)
	}

	// SuperCall with normal args from derived frame.
	vm.Stack = nil
	vm.Push(ObjValue(derivedCtor)) // base - 2: callee
	vm.Push(UninitValue())         // base - 1: this
	base := len(vm.Stack)
	vm.Push(ObjValue(derivedCtor)) // base + 0: newTarget
	vm.Push(NumValue(10))
	vm.Push(NumValue(20))
	pushed, err := vm.SuperCall(base, 2, 0)
	if err != nil || !pushed || enteredArgc != 2 {
		t.Fatalf("SuperCall failed: pushed=%v argc=%d err=%v", pushed, enteredArgc, err)
	}

	// SuperCall with spread array containing holes.
	arrID := vm.Alloc(&Obj{
		Kind:       KindArray,
		ArrayItems: []Value{NumValue(1), UninitValue(), NumValue(3)},
	})
	vm.Push(ObjValue(arrID))
	pushed, err = vm.SuperCall(base, SuperCallSpreadArgs, 0)
	if err != nil || !pushed || enteredArgc != 3 {
		t.Fatalf("spread SuperCall failed: pushed=%v argc=%d err=%v", pushed, enteredArgc, err)
	}

	// SuperBind succeeds once on uninit and rejects double super().
	vm.Push(UninitValue())
	if err := vm.SuperBind(); err != nil {
		t.Fatalf("SuperBind on uninit failed: %v", err)
	}
	vm.Push(ObjValue(instID))
	if err := vm.SuperBind(); err == nil {
		t.Fatalf("expected SuperBind to reject second super() call")
	}
}

func TestDefineMethodNameByKeyAndFields(t *testing.T) {
	vm := NewVM(nil, Limits{}, nil)
	ctor := newClassCtor(vm, "Widget", ClassBase)
	vm.Push(ObjValue(ctor))
	_ = vm.ClassOp(false)

	// Instance method with symbol key.
	iterFn := newPlainClosure(vm, "")
	vm.Push(ObjValue(iterFn))
	if err := vm.DefineMethod(SymIterator, 0); err != nil {
		t.Fatalf("DefineMethod symbol failed: %v", err)
	}
	if got := vm.Text(vm.Peek(iterFn, vm.Names.Name).Str); got != "[Symbol.iterator]" {
		t.Fatalf("expected [Symbol.iterator], got %q", got)
	}

	// Static getter and setter with computed key.
	getFn := newPlainClosure(vm, "")
	vm.Push(vm.StrVal("size"))
	vm.Push(ObjValue(getFn))
	if err := vm.DefineMethod(0, MethodFlagStatic|MethodFlagComputed|MethodFlagGetter); err != nil {
		t.Fatalf("DefineMethod static getter failed: %v", err)
	}
	if got := vm.Text(vm.Peek(getFn, vm.Names.Name).Str); got != "get size" {
		t.Fatalf("expected 'get size', got %q", got)
	}

	setFn := newPlainClosure(vm, "")
	vm.Push(vm.StrVal("size"))
	vm.Push(ObjValue(setFn))
	if err := vm.DefineMethod(0, MethodFlagStatic|MethodFlagComputed|MethodFlagSetter); err != nil {
		t.Fatalf("DefineMethod static setter failed: %v", err)
	}
	if got := vm.Text(vm.Peek(setFn, vm.Names.Name).Str); got != "set size" {
		t.Fatalf("expected 'set size', got %q", got)
	}

	// Reject static 'prototype' property on a class.
	badProtoFn := newPlainClosure(vm, "")
	vm.Push(ObjValue(badProtoFn))
	if err := vm.DefineMethod(vm.Names.Prototype, MethodFlagStatic); err == nil {
		t.Fatalf("expected error defining static prototype")
	}

	// Wire fields and test SetFields / InitFields / InitStatic.
	fieldsFn := newPlainClosure(vm, "")
	vm.Push(ObjValue(fieldsFn))
	vm.SetFields()
	if vm.HomeOf(ObjValue(fieldsFn)).Kind != ValObj {
		t.Fatalf("expected fields closure to have proto as home")
	}

	called := false
	vm.CallOpHook = func(vm *VM, argc int) (bool, error) {
		called = true
		return true, nil
	}
	vm.Push(ObjValue(ctor))
	pushed, err := vm.InitFields(ObjValue(ctor))
	if err != nil || !pushed || !called {
		t.Fatalf("InitFields failed: pushed=%v called=%v err=%v", pushed, called, err)
	}

	// NameByKey names closures and respects static name on classes.
	anon := newPlainClosure(vm, "")
	vm.Push(vm.StrVal("prop"))
	vm.Push(ObjValue(anon))
	if err := vm.NameByKey(NameKeyGetter); err != nil {
		t.Fatalf("NameByKey failed: %v", err)
	}
	if got := vm.Text(vm.Peek(anon, vm.Names.Name).Str); got != "get prop" {
		t.Fatalf("expected 'get prop', got %q", got)
	}

	// DefineClassField creates an enumerable data property on top-of-stack object.
	target := vm.Alloc(NewObj(&vm.Realm.ObjectProto, KindOrdinary))
	vm.Push(ObjValue(target))
	vm.Push(vm.StrVal("count"))
	vm.Push(NumValue(7))
	if err := vm.DefineClassField(0, true); err != nil {
		t.Fatalf("DefineClassField failed: %v", err)
	}
	if got := vm.Peek(target, vm.Atoms.Intern("count")); got.Num != 7 {
		t.Fatalf("expected field count=7, got %+v", got)
	}
}

func TestGetSuperPutSuperAndCtorReturn(t *testing.T) {
	vm := NewVM(nil, Limits{}, nil)
	baseProto := vm.Alloc(NewObj(&vm.Realm.ObjectProto, KindOrdinary))
	subProto := vm.Alloc(NewObj(&baseProto, KindOrdinary))
	inst := vm.Alloc(NewObj(&subProto, KindOrdinary))

	xKey := vm.Atoms.Intern("x")
	vm.DefineFlags(baseProto, xKey, NumValue(99), 0)

	// GetSuper reads data property from home's prototype and keeps receiver when flagged.
	vm.Push(ObjValue(subProto))
	vm.Push(ObjValue(inst))
	sg, err := vm.GetSuper(xKey, SuperFlagKeepThis)
	if err != nil || sg != nil {
		t.Fatalf("GetSuper data failed: sg=%v err=%v", sg, err)
	}
	gotThis := vm.Pop()
	gotVal := vm.Pop()
	if gotThis.Obj != inst || gotVal.Num != 99 {
		t.Fatalf("unexpected GetSuper stack: val=%+v this=%+v", gotVal, gotThis)
	}

	// GetSuper returns SuperGetter when encountering a program getter.
	gKey := vm.Atoms.Intern("g")
	getterFn := newPlainClosure(vm, "get g")
	vm.DefineAccessorHalf(baseProto, gKey, false, ObjValue(getterFn), false)
	vm.Push(ObjValue(subProto))
	vm.Push(ObjValue(inst))
	sg, err = vm.GetSuper(gKey, 0)
	if err != nil || sg == nil || sg.Getter.Obj != getterFn || sg.Receiver.Obj != inst {
		t.Fatalf("expected SuperGetter, got sg=%+v err=%v", sg, err)
	}

	// PutSuper on getter-only property throws TypeError.
	vm.Push(ObjValue(subProto))
	vm.Push(ObjValue(inst))
	vm.Push(NumValue(5))
	if _, err := vm.PutSuper(gKey, 0); err == nil {
		t.Fatalf("expected PutSuper on getter-only property to fail")
	}

	// PutSuper on data property writes to 'this'.
	vm.Push(ObjValue(subProto))
	vm.Push(ObjValue(inst))
	vm.Push(NumValue(123))
	ss, err := vm.PutSuper(xKey, 0)
	if err != nil || ss != nil {
		t.Fatalf("PutSuper data failed: ss=%v err=%v", ss, err)
	}
	if vm.Pop().Num != 123 || vm.Peek(inst, xKey).Num != 123 {
		t.Fatalf("PutSuper did not write 123 onto inst")
	}

	// PutSuper with program setter returns SuperSetter.
	setterFn := newPlainClosure(vm, "set g")
	vm.DefineAccessorHalf(baseProto, gKey, true, ObjValue(setterFn), false)
	vm.Push(ObjValue(subProto))
	vm.Push(ObjValue(inst))
	vm.Push(NumValue(55))
	ss, err = vm.PutSuper(gKey, 0)
	if err != nil || ss == nil || ss.Setter.Obj != setterFn || ss.Value.Num != 55 {
		t.Fatalf("expected SuperSetter, got ss=%+v err=%v", ss, err)
	}

	// CtorReturn rules: object overrides this; derived rejects primitive and uninit this.
	override := vm.Alloc(NewObj(&vm.Realm.ObjectProto, KindOrdinary))
	vm.Push(ObjValue(override))
	vm.Push(ObjValue(inst))
	if err := vm.CtorReturn(true); err != nil || vm.Pop().Obj != override {
		t.Fatalf("CtorReturn object override failed: %v", err)
	}

	vm.Push(NumValue(42))
	vm.Push(ObjValue(inst))
	if err := vm.CtorReturn(true); err == nil {
		t.Fatalf("derived CtorReturn should reject primitive return")
	}

	vm.Push(UndefValue())
	vm.Push(UninitValue())
	if err := vm.CtorReturn(true); err == nil {
		t.Fatalf("derived CtorReturn should reject uninit this")
	}

	vm.Push(NumValue(42))
	vm.Push(ObjValue(inst))
	if err := vm.CtorReturn(false); err != nil || vm.Pop().Obj != inst {
		t.Fatalf("base CtorReturn should return this on primitive return: %v", err)
	}
}

func TestInitStaticThisBeforeSuperAndErrorBranches(t *testing.T) {
	// Test InitStatic sets home to ctor and calls CallOpHook.
	vm := NewVM(nil, Limits{}, nil)
	ctor := newClassCtor(vm, "S", ClassBase)
	staticFn := newPlainClosure(vm, "")
	called := false
	vm.CallOpHook = func(vm *VM, argc int) (bool, error) {
		called = true
		return true, nil
	}
	vm.Push(ObjValue(ctor))
	vm.Push(ObjValue(staticFn))
	pushed, err := vm.InitStatic()
	if err != nil || !pushed || !called || vm.HomeOf(ObjValue(staticFn)).Obj != ctor {
		t.Fatalf("InitStatic failed: pushed=%v called=%v err=%v", pushed, called, err)
	}

	// Test ThisBeforeSuper returns a ReferenceError.
	refErr := vm.ThisBeforeSuper()
	refID, _ := refErr.AsObj()
	if got := vm.ErrorToString(refID); !strings.Contains(got, "Must call super constructor") {
		t.Fatalf("unexpected ThisBeforeSuper: %s", got)
	}

	// Test GetSuper and PutSuper error on missing home prototype and non-object this.
	noProto := vm.Alloc(NewObj(nil, KindOrdinary))
	vm.Push(ObjValue(noProto))
	vm.Push(ObjValue(ctor))
	if _, err := vm.GetSuper(vm.Atoms.Intern("x"), 0); err == nil {
		t.Fatalf("expected GetSuper error when home has no prototype")
	}

	subProto := vm.Alloc(NewObj(&vm.Realm.ObjectProto, KindOrdinary))
	vm.Push(ObjValue(subProto))
	vm.Push(NumValue(1))
	vm.Push(NumValue(2))
	if _, err := vm.PutSuper(vm.Atoms.Intern("x"), 0); err == nil {
		t.Fatalf("expected PutSuper error on primitive this")
	}
}

// anyErrorCtor returns one of the realm's Error constructors.
func anyErrorCtor(vm *VM) ID {
	for id := range vm.Realm.ErrorCtors {
		return id
	}
	panic("realm has no Error constructors")
}

func errText(vm *VM, err error) string {
	v, ok := UnwrapVMError(err)
	if !ok {
		return err.Error()
	}
	if id, isObj := v.AsObj(); isObj {
		return vm.ErrorToString(id)
	}
	return vm.QuietString(v)
}

func TestClassNamesAndShown(t *testing.T) {
	vm := NewVM(nil, Limits{}, nil)

	// Non-closures and out-of-heap values are not classes.
	if vm.ClassOf(NumValue(1)) != ClassNone || vm.ClassOf(ObjValue(ID(len(vm.Heap)+5))) != ClassNone ||
		vm.ClassOf(ObjValue(plainObjOf(vm))) != ClassNone {
		t.Fatalf("expected ClassNone")
	}

	// Unnamed classes are described by their name value.
	anon := newClassCtor(vm, "", ClassBase)
	if got := errText(vm, ThrowValue(vm.ClassCallError(anon))); !strings.Contains(got, "Class constructor undefined cannot be invoked") {
		t.Fatalf("unexpected ClassCallError: %s", got)
	}
	if vm.ClassShown(anon) != "[class (anonymous)]" || vm.ownName(anon) != "" {
		t.Fatalf("unexpected anonymous ClassShown %q", vm.ClassShown(anon))
	}

	// A derived class shows its named parent; an unnamed parent is omitted.
	base := newClassCtor(vm, "Base", ClassBase)
	derived := newClassCtor(vm, "Derived", ClassDerived)
	vm.Heap[derived].Proto = &base
	if got := vm.ClassShown(derived); got != "[class Derived extends Base]" {
		t.Fatalf("unexpected derived ClassShown %q", got)
	}
	vm.Heap[derived].Proto = &anon
	if got := vm.ClassShown(derived); got != "[class Derived]" {
		t.Fatalf("unexpected derived ClassShown with anonymous parent %q", got)
	}

	// Built-in constructors without a string name are described by their name value.
	native := vm.Alloc(&Obj{Kind: KindNative, Native: &NativeData{Ctor: true}})
	vm.Push(ObjValue(native))
	if _, err := vm.classParent(); err == nil || !strings.Contains(errText(vm, err), "Extending the built-in undefined") {
		t.Fatalf("expected built-in extends error, got %v", err)
	}

	// HomeOf only reads closures.
	if vm.HomeOf(NumValue(1)).Kind != ValUndef || vm.HomeOf(ObjValue(native)).Kind != ValUndef ||
		vm.HomeOf(ObjValue(ID(len(vm.Heap)+5))).Kind != ValUndef {
		t.Fatalf("expected undefined homes")
	}

	// DefineFlags ignores ids outside the heap.
	vm.DefineFlags(ID(len(vm.Heap)+5), vm.Names.Name, NumValue(1), 0)
}

func plainObjOf(vm *VM) ID {
	return vm.Alloc(NewObj(&vm.Realm.ObjectProto, KindOrdinary))
}

func TestInstanceClassName(t *testing.T) {
	vm := NewVM(nil, Limits{}, nil)
	ctorKey := vm.Names.Constructor
	instOf := func(proto ID) ID { return vm.Alloc(NewObj(&proto, KindOrdinary)) }

	if _, ok := vm.InstanceClassName(ID(len(vm.Heap) + 5)); ok {
		t.Fatalf("out-of-heap id should have no class name")
	}
	if _, ok := vm.InstanceClassName(vm.Alloc(NewObj(nil, KindOrdinary))); ok {
		t.Fatalf("prototype-less object should have no class name")
	}

	proto := plainObjOf(vm)
	if _, ok := vm.InstanceClassName(instOf(proto)); ok {
		t.Fatalf("prototype without constructor should have no class name")
	}

	accessorProto := plainObjOf(vm)
	vm.DefineAccessorHalf(accessorProto, ctorKey, false, ObjValue(newPlainClosure(vm, "get")), false)
	if _, ok := vm.InstanceClassName(instOf(accessorProto)); ok {
		t.Fatalf("accessor constructor should have no class name")
	}

	fnProto := plainObjOf(vm)
	vm.DefineFlags(fnProto, ctorKey, ObjValue(newPlainClosure(vm, "f")), PropHidden)
	if _, ok := vm.InstanceClassName(instOf(fnProto)); ok {
		t.Fatalf("plain function constructor should have no class name")
	}

	anonProto := plainObjOf(vm)
	vm.DefineFlags(anonProto, ctorKey, ObjValue(newClassCtor(vm, "", ClassBase)), PropHidden)
	if _, ok := vm.InstanceClassName(instOf(anonProto)); ok {
		t.Fatalf("anonymous class should have no class name")
	}

	namedProto := plainObjOf(vm)
	vm.DefineFlags(namedProto, ctorKey, ObjValue(newClassCtor(vm, "Point", ClassBase)), PropHidden)
	if name, ok := vm.InstanceClassName(instOf(namedProto)); !ok || name != "Point" {
		t.Fatalf("expected Point, got %q %v", name, ok)
	}
}

func TestDefineMethodNameByKeyEdges(t *testing.T) {
	vm := NewVM(nil, Limits{}, nil)
	ctor := newClassCtor(vm, "K", ClassBase)
	vm.Push(ObjValue(ctor))
	if err := vm.ClassOp(false); err != nil {
		t.Fatalf("ClassOp failed: %v", err)
	}

	// A non-object method value is ignored.
	vm.Push(NumValue(1))
	if err := vm.DefineMethod(vm.Atoms.Intern("m"), 0); err != nil {
		t.Fatalf("unexpected DefineMethod error %v", err)
	}
	vm.Stack = nil

	nameOf := func(id ID) Value { return vm.Peek(id, vm.Names.Name) }
	run := func(key Value, fn Value, mode uint8) error {
		vm.Stack = nil
		vm.Push(key)
		vm.Push(fn)
		return vm.NameByKey(mode)
	}

	// Non-objects, natives, and ids outside the heap are not named.
	native := vm.Alloc(&Obj{Kind: KindNative, Native: &NativeData{}})
	for _, fn := range []Value{NumValue(1), ObjValue(native), ObjValue(ID(len(vm.Heap) + 5))} {
		if err := run(vm.StrVal("k"), fn, NameKeyPlain); err != nil {
			t.Fatalf("unexpected NameByKey error %v", err)
		}
	}
	if nameOf(native).Kind != ValUndef {
		t.Fatalf("native should not be named")
	}

	// Plain and setter names; symbols show in brackets.
	fn := newPlainClosure(vm, "")
	_ = run(vm.StrVal("k"), ObjValue(fn), NameKeyPlain)
	if vm.Text(nameOf(fn).Str) != "k" {
		t.Fatalf("expected plain name, got %+v", nameOf(fn))
	}
	_ = run(vm.StrVal("k"), ObjValue(fn), NameKeySetter)
	if vm.Text(nameOf(fn).Str) != "set k" {
		t.Fatalf("expected setter name, got %+v", nameOf(fn))
	}

	// A class with a string name is renamed; a static non-string or accessor name is kept.
	cls := newClassCtor(vm, "Old", ClassBase)
	_ = run(vm.StrVal("New"), ObjValue(cls), NameKeyPlain)
	if vm.Text(nameOf(cls).Str) != "New" {
		t.Fatalf("expected class rename, got %+v", nameOf(cls))
	}
	vm.DefineFlags(cls, vm.Names.Name, NumValue(7), 0)
	_ = run(vm.StrVal("Other"), ObjValue(cls), NameKeyPlain)
	if nameOf(cls).Num != 7 {
		t.Fatalf("static non-string name should be kept, got %+v", nameOf(cls))
	}
	acc := newClassCtor(vm, "", ClassBase)
	vm.DefineAccessorHalf(acc, vm.Names.Name, false, ObjValue(newPlainClosure(vm, "get name")), false)
	_ = run(vm.StrVal("Other"), ObjValue(acc), NameKeyPlain)
	if p := vm.Heap[acc].Props.Prop(vm.Names.Name); p == nil || p.Flags&PropAccessor == 0 {
		t.Fatalf("static accessor name should be kept")
	}

	// Classes without instance fields push undefined instead of calling.
	vm.Stack = nil
	vm.Push(ObjValue(plainObjOf(vm)))
	if pushed, err := vm.InitFields(ObjValue(ctor)); err != nil || pushed || vm.Pop().Kind != ValUndef {
		t.Fatalf("expected undefined fields result, pushed=%v err=%v", pushed, err)
	}
	vm.Push(ObjValue(plainObjOf(vm)))
	if pushed, err := vm.InitFields(NumValue(1)); err != nil || pushed {
		t.Fatalf("expected no fields for non-object callee, pushed=%v err=%v", pushed, err)
	}

	// Class fields need an object target and an extensible one.
	vm.Stack = nil
	vm.Push(NumValue(1))
	vm.Push(NumValue(2))
	if err := vm.DefineClassField(vm.Atoms.Intern("f"), false); err != nil {
		t.Fatalf("non-object field target should be ignored, got %v", err)
	}
	frozen := plainObjOf(vm)
	vm.Heap[frozen].NotExtensible = true
	vm.Stack = nil
	vm.Push(ObjValue(frozen))
	vm.Push(NumValue(2))
	if err := vm.DefineClassField(vm.Atoms.Intern("f"), false); err == nil || !strings.Contains(errText(vm, err), "Cannot define property f.") {
		t.Fatalf("expected define failure, got %v", err)
	}
}

func TestSuperCallParents(t *testing.T) {
	vm := NewVM(nil, Limits{}, nil)
	callFrame := func(parent *ID, args ...Value) int {
		callee := newClassCtor(vm, "D", ClassDerived)
		vm.Heap[callee].Proto = parent
		vm.Stack = nil
		vm.Push(ObjValue(callee))
		vm.Push(UninitValue())
		base := len(vm.Stack)
		vm.Push(ObjValue(callee))
		for _, a := range args {
			vm.Push(a)
		}
		return base
	}

	// An Error parent is constructed natively for new.target; spread args need not be an array.
	errCtor := anyErrorCtor(vm)
	base := callFrame(&errCtor, vm.StrVal("msg"))
	pushed, err := vm.SuperCall(base, 1, 0)
	if err != nil || pushed || vm.NewTarget != nil {
		t.Fatalf("Error SuperCall failed: pushed=%v err=%v", pushed, err)
	}
	if id, ok := vm.Top().AsObj(); !ok || vm.Heap[id].Kind != KindError {
		t.Fatalf("expected constructed error on top, got %+v", vm.Top())
	}
	base = callFrame(&errCtor, NumValue(1))
	if _, err := vm.SuperCall(base, SuperCallSpreadArgs, 0); err != nil {
		t.Fatalf("Error SuperCall with non-array spread failed: %v", err)
	}

	// Parents that cannot construct throw, including a missing parent.
	obj := plainObjOf(vm)
	base = callFrame(&obj)
	if _, err := vm.SuperCall(base, 0, 0); err == nil || !strings.Contains(errText(vm, err), "of anonymous class is not a constructor") {
		t.Fatalf("expected non-constructor parent error, got %v", err)
	}
	if len(vm.Stack) != base+1 {
		t.Fatalf("failed SuperCall should drop its frame, stack=%d base=%d", len(vm.Stack), base)
	}
	base = callFrame(nil)
	if _, err := vm.SuperCall(base, 0, 0); err == nil || !strings.Contains(errText(vm, err), "Super constructor null") {
		t.Fatalf("expected null parent error, got %v", err)
	}
}

func TestGetSuperEdges(t *testing.T) {
	vm := NewVM(nil, Limits{}, nil)
	baseProto := plainObjOf(vm)
	home := vm.Alloc(NewObj(&baseProto, KindOrdinary))
	inst := plainObjOf(vm)
	get := func(homeID ID, this Value, key Atom, flags uint8, computed ...Value) (*SuperGetter, error) {
		vm.Stack = nil
		vm.Push(ObjValue(homeID))
		vm.Push(this)
		for _, k := range computed {
			vm.Push(k)
		}
		return vm.GetSuper(key, flags)
	}

	// Computed keys resolve before reading.
	vm.DefineFlags(baseProto, vm.Atoms.Intern("c"), NumValue(4), 0)
	if sg, err := get(home, ObjValue(inst), 0, SuperFlagComputed, vm.StrVal("c")); err != nil || sg != nil || vm.Pop().Num != 4 {
		t.Fatalf("computed GetSuper failed: %v", err)
	}

	// A built-in accessor slot reads the receiver's own value, or throws for receivers without it.
	length := vm.Names.Length
	vm.DefineFlags(baseProto, length, UninitValue(), PropHidden)
	if _, err := get(home, ObjValue(inst), length, 0); err == nil || !strings.Contains(errText(vm, err), "incompatible receiver") {
		t.Fatalf("expected accessor error, got %v", err)
	}
	arr := vm.Alloc(&Obj{Kind: KindArray, ArrayItems: []Value{NumValue(1), NumValue(2)}})
	if _, err := get(home, ObjValue(arr), length, 0); err != nil || vm.Pop().Num != 2 {
		t.Fatalf("expected companion length, got %v", err)
	}

	// Exotic own properties on the super chain are read; a missing key reads undefined.
	arrProto := vm.Alloc(&Obj{Kind: KindArray, ArrayItems: []Value{NumValue(9)}})
	arrHome := vm.Alloc(NewObj(&arrProto, KindOrdinary))
	if _, err := get(arrHome, ObjValue(inst), vm.Atoms.Intern("0"), 0); err != nil || vm.Pop().Num != 9 {
		t.Fatalf("expected exotic item read, got %v", err)
	}
	if _, err := get(arrHome, ObjValue(inst), vm.Atoms.Intern("missing"), 0); err != nil || vm.Pop().Kind != ValUndef {
		t.Fatalf("expected undefined read, got %v", err)
	}

	// A prototype outside the heap ends the walk.
	dangling := ID(len(vm.Heap) + 50)
	lostHome := vm.Alloc(NewObj(&dangling, KindOrdinary))
	if _, err := get(lostHome, ObjValue(inst), vm.Atoms.Intern("x"), 0); err != nil || vm.Pop().Kind != ValUndef {
		t.Fatalf("expected undefined from dangling chain, got %v", err)
	}
}

func TestPutSuperEdges(t *testing.T) {
	vm := NewVM(nil, Limits{}, nil)
	baseProto := plainObjOf(vm)
	home := vm.Alloc(NewObj(&baseProto, KindOrdinary))
	put := func(homeID ID, this Value, key Atom, v Value, flags uint8, computed ...Value) (*SuperSetter, error) {
		vm.Stack = nil
		vm.Push(ObjValue(homeID))
		vm.Push(this)
		for _, k := range computed {
			vm.Push(k)
		}
		vm.Push(v)
		return vm.PutSuper(key, flags)
	}
	inst := plainObjOf(vm)

	// Computed keys resolve before writing.
	if ss, err := put(home, ObjValue(inst), 0, NumValue(3), SuperFlagComputed, vm.StrVal("c")); err != nil || ss != nil ||
		vm.Peek(inst, vm.Atoms.Intern("c")).Num != 3 {
		t.Fatalf("computed PutSuper failed: %v", err)
	}

	// Built-in accessor slots are getter-only for super writes.
	slot := vm.Atoms.Intern("slot")
	vm.DefineFlags(baseProto, slot, UninitValue(), PropHidden)
	if _, err := put(home, ObjValue(inst), slot, NumValue(1), 0); err == nil || !strings.Contains(errText(vm, err), "which has only a getter") {
		t.Fatalf("expected getter-only error, got %v", err)
	}

	// Companion setters run immediately on the receiver.
	var setArgs []Value
	companion := vm.Alloc(&Obj{Kind: KindNative, Native: &NativeData{Companion: true, Fn: func(_ *VM, c NativeArgs) (Value, error) {
		setArgs = c.Args
		return UndefValue(), nil
	}}})
	comp := vm.Atoms.Intern("comp")
	vm.DefineAccessorHalf(baseProto, comp, true, ObjValue(companion), false)
	if ss, err := put(home, ObjValue(inst), comp, NumValue(6), 0); err != nil || ss != nil || len(setArgs) != 1 || vm.Pop().Num != 6 {
		t.Fatalf("expected companion set, got ss=%v err=%v args=%v", ss, err, setArgs)
	}
	failing := vm.Alloc(&Obj{Kind: KindNative, Native: &NativeData{Companion: true, Fn: func(vm *VM, _ NativeArgs) (Value, error) {
		return UndefValue(), ThrowValue(vm.TypeError("set refused"))
	}}})
	refused := vm.Atoms.Intern("refused")
	vm.DefineAccessorHalf(baseProto, refused, true, ObjValue(failing), false)
	if _, err := put(home, ObjValue(inst), refused, NumValue(6), 0); err == nil || !strings.Contains(errText(vm, err), "set refused") {
		t.Fatalf("expected companion set error, got %v", err)
	}

	// Exotic own properties and dangling chains fall through to a plain write on this.
	arrProto := vm.Alloc(&Obj{Kind: KindArray, ArrayItems: []Value{NumValue(9)}})
	arrHome := vm.Alloc(NewObj(&arrProto, KindOrdinary))
	if _, err := put(arrHome, ObjValue(inst), vm.Names.Length, NumValue(5), 0); err != nil || vm.Peek(inst, vm.Names.Length).Num != 5 {
		t.Fatalf("expected write past exotic property, got %v", err)
	}
	dangling := ID(len(vm.Heap) + 50)
	lostHome := vm.Alloc(NewObj(&dangling, KindOrdinary))
	if _, err := put(lostHome, ObjValue(inst), vm.Atoms.Intern("d"), NumValue(1), 0); err != nil {
		t.Fatalf("expected write with dangling chain, got %v", err)
	}

	// Writes to this obey extensibility and its own accessors.
	frozen := plainObjOf(vm)
	vm.Heap[frozen].NotExtensible = true
	if _, err := put(home, ObjValue(frozen), vm.Atoms.Intern("n"), NumValue(1), 0); err == nil || !strings.Contains(errText(vm, err), "not extensible") {
		t.Fatalf("expected non-extensible error, got %v", err)
	}
	own := plainObjOf(vm)
	setter := newPlainClosure(vm, "set own")
	vm.DefineAccessorHalf(own, vm.Atoms.Intern("own"), true, ObjValue(setter), false)
	if ss, err := put(home, ObjValue(own), vm.Atoms.Intern("own"), NumValue(2), 0); err != nil || ss == nil || ss.Setter.Obj != setter || ss.Value.Num != 2 {
		t.Fatalf("expected own setter, got ss=%+v err=%v", ss, err)
	}
	vm.DefineAccessorHalf(own, vm.Atoms.Intern("ro"), false, ObjValue(newPlainClosure(vm, "get ro")), false)
	if _, err := put(home, ObjValue(own), vm.Atoms.Intern("ro"), NumValue(2), 0); err == nil || !strings.Contains(errText(vm, err), "has only a getter") {
		t.Fatalf("expected own getter-only error, got %v", err)
	}
}

// TestClassEdgeBranches exercises defensive class helper paths for missing names,
// constructor entry failures, and prototype-less super home objects.
func TestClassEdgeBranches(t *testing.T) {
	vm := NewVM(nil, Limits{}, nil)

	// hasStaticName returns false when a class has no 'name' property at all.
	noNameCtor := newClassCtor(vm, "", ClassBase)
	vm.Heap[noNameCtor].Props.Items = nil
	if vm.hasStaticName(noNameCtor) {
		t.Fatalf("expected hasStaticName=false when class has no name property")
	}

	// SuperCall propagates ConstructClass error when EnterClosure fails.
	parentCtor := newClassCtor(vm, "Parent", ClassBase)
	childCtor := newClassCtor(vm, "Child", ClassDerived)
	vm.Heap[childCtor].Proto = &parentCtor
	vm.EnterClosureHook = func(_ *VM, _ ID, _ int, _ int) error {
		return ThrowValue(vm.RangeError("Maximum call stack size exceeded"))
	}

	vm.Stack = nil
	vm.Push(ObjValue(childCtor)) // base-2: callee
	vm.Push(UndefValue())        // base-1: this
	base := len(vm.Stack)
	vm.Push(ObjValue(childCtor)) // base+0: newTarget
	if pushed, err := vm.SuperCall(base, 0, 0); pushed || err == nil || !strings.Contains(errText(vm, err), "Maximum call stack") {
		t.Fatalf("expected SuperCall error propagation, got pushed=%v err=%v", pushed, err)
	}
	vm.EnterClosureHook = nil

	// PutSuper returns error when home object has no prototype.
	orphanHome := vm.Alloc(NewObj(nil, KindOrdinary))
	inst := plainObjOf(vm)
	vm.Stack = nil
	vm.Push(ObjValue(orphanHome))
	vm.Push(ObjValue(inst))
	vm.Push(NumValue(42))
	if ss, err := vm.PutSuper(vm.Atoms.Intern("x"), 0); ss != nil || err == nil || !strings.Contains(errText(vm, err), "home object has no prototype") {
		t.Fatalf("expected PutSuper superBase error, got ss=%+v err=%v", ss, err)
	}
}
