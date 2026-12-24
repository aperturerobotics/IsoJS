package bytes

import (
	"math"
	"slices"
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
	ctor := m.NativeFunction("TypedArray", 0, abstractTypedArray, vm.Undef())
	m.Obj(ctor.Obj()).Flags |= vm.FlagConstructor
	m.DefineConst(ctor.Obj(), m.Names.Prototype, vm.ObjVal(proto))
	m.DefineHidden(proto, m.Names.Constructor, ctor)

	// Define the shared members. Each finds the receiver's kind and runs that
	// kind's own function, so the kinds' behavior stays in one place.
	setupAccessors(m, proto, ElemI8.Name(), viewKeys...)
	tag := m.NativeFunction("get [Symbol.toStringTag]", 0, typedTag, vm.Undef())
	m.DefineGetter(proto, vm.SymToStringTag, tag)
	shared := sharedMethods()
	for _, f := range shared {
		m.Method(proto, f.name, f.length, f.fn)
	}
	m.DefineHidden(proto, vm.SymIterator, m.GetObj(proto, m.Atoms.Intern("values")))
	m.Method(ctor.Obj(), "from", 1, sharedStatic("from", func(k *typedKind) vm.HostFn { return k.from }))
	m.Method(ctor.Obj(), "of", 0, sharedStatic("of", func(k *typedKind) vm.HostFn { return k.of }))

	// Take the members off each kind and put the kind under the parent.
	for _, e := range TypedElems {
		p := m.Realm.BytesProtos[e.Code()]
		c := m.GetObj(p, m.Names.Constructor).Obj()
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

// sharedStatic runs the static pick names on the kind the receiver is, or
// extends.
//
//go:noinline
func sharedStatic(name string, pick func(*typedKind) vm.HostFn) vm.HostFn {
	return func(m *vm.VM, this vm.Value, args []vm.Value, callee vm.ID) (vm.Value, error) {
		if this.Kind == vm.KindObj {
			for id := this.Obj(); id != vm.NoID; id = m.Obj(id).Proto {
				for i, e := range TypedElems {
					if m.GetObj(m.Realm.BytesProtos[e.Code()], m.Names.Constructor) == vm.ObjVal(id) {
						return pick(&typedKinds()[i])(m, this, args, callee)
					}
				}
			}
		}
		return vm.Undef(), m.ThrowTypeError("TypedArray." + name + " must be called on a typed array constructor.")
	}
}
