package bytes

import (
	"math"
	"slices"
	"strconv"
	"sync"

	"github.com/aperturerobotics/isojs/vm"
)

// SetupIntrinsic gives the typed array kinds the parent the language calls
// %TypedArray%: a constructor that only its kinds may stand in for, whose
// statics and prototype members serve every kind. psychoscript has no such
// parent and defines each member on each kind, as Setup does, so only a
// session with the standard surface has it. The members move: a kind keeps
// its constructor, its element size and Uint8Array's Base64 and hex methods.
func SetupIntrinsic(m *vm.VM) {
	// Make the constructor and link it with its prototype.
	proto := m.NewObject()
	ctor := m.NativeFunction(abstractName, 0, abstractTypedArray, vm.Undef())
	m.Obj(ctor.Obj()).Flags |= vm.FlagConstructor
	m.DefineConst(ctor.Obj(), m.Names.Prototype, vm.ObjVal(proto))
	m.DefineHidden(proto, m.Names.Constructor, ctor)

	// Define the shared members. Each finds the receiver's kind and runs that
	// kind's own function, so the kinds' behavior stays in one place.
	setupAccessors(m, proto, abstractName, viewKeys...)
	tag := m.BorrowArgs(m.NativeFunction("get [Symbol.toStringTag]", 0, typedTag, vm.Undef()))
	m.DefineGetter(proto, vm.SymToStringTag, tag)
	shared := sharedMethods()
	for _, f := range shared {
		m.BorrowArgs(m.Method(proto, f.name, f.length, f.fn))
	}
	m.DefineHidden(proto, vm.SymIterator, m.GetObj(proto, m.Atoms.Intern("values")))
	m.BorrowArgs(m.Method(ctor.Obj(), "from", 1, sharedStatic("from", func(k *typedKind) vm.HostFn { return k.from }, fromCustom)))
	m.Method(ctor.Obj(), "of", 0, sharedStatic("of", func(k *typedKind) vm.HostFn { return k.of }, ofCustom))

	// Take the members off each kind and put the kind under the parent.
	for _, e := range TypedElems {
		p, c := m.Realm.BytesProtos[e.Code()], m.Realm.BytesCtors[e.Code()]
		for _, key := range viewKeys {
			_ = m.DeleteProp(p, m.Atoms.Intern(key))
		}
		for _, f := range shared {
			_ = m.DeleteProp(p, m.Atoms.Intern(f.name))
		}
		_ = m.DeleteProp(p, vm.SymIterator)
		_ = m.DeleteProp(c, m.Atoms.Intern("from"))
		_ = m.DeleteProp(c, m.Atoms.Intern("of"))
		m.Obj(p).Proto, m.Obj(c).Proto = proto, ctor.Obj()
	}
}

// abstractTypedArray is %TypedArray% called or constructed itself.
func abstractTypedArray(m *vm.VM, _ vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
	return vm.Undef(), m.ThrowTypeError("Abstract class TypedArray not directly constructable")
}

// typedTag is the Symbol.toStringTag getter: the receiver's kind, or
// undefined for anything but a typed array.
func typedTag(m *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
	if b, ok := AsTyped(m, this); ok {
		return m.StrVal(b.Elem.Name()), nil
	}
	return vm.Undef(), nil
}

// sharedMethods holds the methods every kind has, built once per process:
// Int8Array's, as only Uint8Array has any of its own.
var sharedMethods = sync.OnceValue(func() []typedMethod {
	out := slices.Clone(typedKinds()[slices.Index(TypedElems[:], ElemI8)].methods)
	for i := range out {
		out[i].fn = sharedMethod(out[i].name)
	}
	return out
})

// sharedMethod runs the method name of the receiver's kind.
//
//go:noinline
func sharedMethod(name string) vm.HostFn {
	// Find each kind's function; ArrayBuffer and DataView have none.
	var fns [math.MaxUint8 + 1]vm.HostFn
	for i, k := range typedKinds() {
		at := slices.IndexFunc(k.methods, func(f typedMethod) bool { return f.name == name })
		fns[TypedElems[i]] = k.methods[at].fn
	}
	return func(m *vm.VM, this vm.Value, args []vm.Value, callee vm.ID) (vm.Value, error) {
		if this.Kind == vm.KindObj {
			if b := m.Obj(this.Obj()).Bytes(); b != nil && fns[b.Elem] != nil {
				return fns[b.Elem](m, this, args, callee)
			}
		}
		return vm.Undef(), m.ThrowIncompatible("TypedArray.prototype."+name, this)
	}
}

// sharedStatic runs the static pick names when the receiver is a kind's own
// constructor, and custom on any other constructor, such as a subclass.
//
//go:noinline
func sharedStatic(name string, pick func(*typedKind) vm.HostFn, custom func(m *vm.VM, ctor vm.Value, args []vm.Value) (vm.Value, error)) vm.HostFn {
	return func(m *vm.VM, this vm.Value, args []vm.Value, callee vm.ID) (vm.Value, error) {
		// Only a constructor can make the result.
		if !m.IsConstructor(this) {
			return vm.Undef(), m.ThrowTypeError("TypedArray." + name + " must be called on a constructor.")
		}

		// A kind's own constructor needs no call to make its array.
		for i, e := range TypedElems {
			if m.Realm.BytesCtors[e.Code()] == this.Obj() {
				return pick(&typedKinds()[i])(m, this, args, callee)
			}
		}
		return custom(m, this, args)
	}
}

// fromCustom is %TypedArray%.from(source, mapFn, thisArg) on constructor
// ctor. It drains an iterable before it makes the array, and reads an
// array-like's values one by one as it stores them.
func fromCustom(m *vm.VM, ctor vm.Value, args []vm.Value) (vm.Value, error) {
	// A mapFn must be a callback, checked before the source is read.
	const name = "TypedArray.from"
	src, mapFn, thisArg := vm.Arg(args, 0), vm.Arg(args, 1), vm.Arg(args, 2)
	hasMap := mapFn.Kind != vm.KindUndef
	if hasMap {
		if err := m.RequireCallback(mapFn, name); err != nil {
			return vm.Undef(), err
		}
	}
	if src.IsNullish() {
		return vm.Undef(), m.ThrowTypeError(name + " expects an iterable or array-like value.")
	}

	// Find the values: an iterable's all at once, or an array-like's count.
	var items []vm.Value
	n, like := 0, !m.IsIterable(src)
	if like {
		var err error
		if n, err = sourceLength(m, src); err != nil {
			return vm.Undef(), err
		}
	} else {
		items = make([]vm.Value, 0, m.SizeHint(src))
		if err := m.EachIterable(src, func(x vm.Value) error {
			items = append(items, x)
			m.FuelStep()
			return nil
		}); err != nil {
			return vm.Undef(), err
		}
		n = len(items)
	}

	// Make the array, then read, map and store each value in turn.
	out, err := createTyped(m, ctor, n)
	if err != nil {
		return vm.Undef(), err
	}
	for i := range n {
		var item vm.Value
		if like {
			item, err = m.Get(src.Obj(), m.Atoms.Intern(strconv.Itoa(i)))
		} else {
			item = items[i]
		}
		if err == nil && hasMap {
			item, err = m.InvokeCounted(mapFn, thisArg, []vm.Value{item, vm.NumVal(float64(i))})
		}
		if err == nil {
			err = BytesRef(m, out.Obj()).SetValue(m, i, item)
		}
		if err != nil {
			return vm.Undef(), err
		}
		m.FuelStep()
	}
	return out, nil
}

// ofCustom is %TypedArray%.of(...items) on constructor ctor.
func ofCustom(m *vm.VM, ctor vm.Value, args []vm.Value) (vm.Value, error) {
	// Make the array, then store each argument.
	out, err := createTyped(m, ctor, len(args))
	if err != nil {
		return vm.Undef(), err
	}
	for i, item := range args {
		if err := BytesRef(m, out.Obj()).SetValue(m, i, item); err != nil {
			return vm.Undef(), err
		}
	}
	return out, nil
}

// sourceLength is the length of array-like src: its length property as an
// integer from zero to the array limit. A primitive that does not iterate has
// none.
func sourceLength(m *vm.VM, src vm.Value) (int, error) {
	// Read the length and convert it, which may call the program.
	if src.Kind != vm.KindObj {
		return 0, nil
	}
	v, err := m.Get(src.Obj(), m.Names.Length)
	if err != nil {
		return 0, err
	}
	n, err := viewInteger(m, v)
	if err != nil {
		return 0, err
	}

	// Hold it to the array limit; a negative length is zero.
	if n > float64(m.MaxArrayLength()) {
		return 0, m.ThrowRangeError("Invalid array length")
	}
	return int(max(n, 0)), nil
}

// createTyped is new ctor(n), which must give a typed array of n elements or
// more.
func createTyped(m *vm.VM, ctor vm.Value, n int) (vm.Value, error) {
	// Construct it, then check what the constructor gave.
	out, err := m.Construct(ctor, []vm.Value{vm.NumVal(float64(n))})
	if err != nil {
		return vm.Undef(), err
	}
	b, ok := AsTyped(m, out)
	if !ok {
		return vm.Undef(), m.ThrowTypeError("The constructor must return a typed array, received " + m.DescribeValue(out) + ".")
	}
	if b.Len < n {
		return vm.Undef(), m.ThrowTypeError("The constructor returned a typed array of length " + strconv.Itoa(b.Len) + ", shorter than " + strconv.Itoa(n) + ".")
	}
	return out, nil
}
