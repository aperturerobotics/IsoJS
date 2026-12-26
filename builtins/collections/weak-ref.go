package collections

import (
	"github.com/aperturerobotics/isojs/vm"
)

// setupWeakRef registers WeakRef and FinalizationRegistry, which psychoscript
// does not have. Like WeakMap, both hold only objects.
func setupWeakRef(m *vm.VM) {
	// WeakRef: each constructor carries its prototype as its data.
	wrp := m.Plain(m.Realm.ObjectProto)
	m.Ctor("WeakRef", 1, newWeakRef, wrp, vm.ObjVal(wrp))
	m.BorrowArgs(m.Method(wrp, "deref", 0, weakDeref))

	// FinalizationRegistry.
	frp := m.Plain(m.Realm.ObjectProto)
	m.Ctor("FinalizationRegistry", 1, newFinalizationRegistry, frp, vm.ObjVal(frp))
	m.BorrowArgs(m.Method(frp, "register", 2, finalizationRegister))
	m.BorrowArgs(m.Method(frp, "unregister", 1, finalizationUnregister))
}

// newWeakRef is new WeakRef(target).
func newWeakRef(m *vm.VM, this vm.Value, args []vm.Value, callee vm.ID) (vm.Value, error) {
	// Refuse a plain call, then a target that cannot be held weakly.
	if this.Kind != vm.KindUninit {
		return vm.Undef(), m.ThrowTypeError("Constructor WeakRef requires 'new'.")
	}
	target := vm.Arg(args, 0)
	if err := weakKey(m, target, "as WeakRef target"); err != nil {
		return vm.Undef(), err
	}
	return m.NewWeakRef(m.CalleeData(callee).Obj(), target.Obj()), nil
}

// weakDeref is WeakRef.prototype.deref: the target, or undefined once it was
// collected.
func weakDeref(m *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
	if this.Kind == vm.KindObj {
		if d := m.Obj(this.Obj()).WeakRef(); d != nil {
			return m.Deref(d), nil
		}
	}
	return vm.Undef(), m.ThrowIncompatible("WeakRef.prototype.deref", this)
}

// newFinalizationRegistry is new FinalizationRegistry(cleanupCallback).
func newFinalizationRegistry(m *vm.VM, this vm.Value, args []vm.Value, callee vm.ID) (vm.Value, error) {
	// Refuse a plain call, then a callback that is no function.
	if this.Kind != vm.KindUninit {
		return vm.Undef(), m.ThrowTypeError("Constructor FinalizationRegistry requires 'new'.")
	}
	cb := vm.Arg(args, 0)
	if !m.SupportedCallback(cb) {
		return vm.Undef(), m.ThrowTypeError("new FinalizationRegistry(...) expects a function callback.")
	}
	return m.NewFinalizationRegistry(m.CalleeData(callee).Obj(), cb), nil
}

// finalizationData is the registrations of this when it is a
// FinalizationRegistry, and otherwise the incompatible receiver TypeError for
// method.
func finalizationData(m *vm.VM, this vm.Value, method string) (*vm.FinalizationData, error) {
	if this.Kind == vm.KindObj {
		if d := m.Obj(this.Obj()).Finalization(); d != nil {
			return d, nil
		}
	}
	return nil, m.ThrowIncompatible("FinalizationRegistry.prototype."+method, this)
}

// finalizationRegister is FinalizationRegistry.prototype.register.
func finalizationRegister(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Check the receiver and the target. A target that is its own held value
	// would never be collected.
	d, err := finalizationData(m, this, "register")
	if err != nil {
		return vm.Undef(), err
	}
	target, held, token := vm.Arg(args, 0), vm.Arg(args, 1), vm.Arg(args, 2)
	if err := weakKey(m, target, "as FinalizationRegistry target"); err != nil {
		return vm.Undef(), err
	}
	if held.Kind == vm.KindObj && held.Obj() == target.Obj() {
		return vm.Undef(), m.ThrowTypeError("FinalizationRegistry.prototype.register expects a held value other than the target.")
	}

	// The token may be left out.
	tokenID := vm.NoID
	if token.Kind != vm.KindUndef {
		if err := weakKey(m, token, "as unregister token"); err != nil {
			return vm.Undef(), err
		}
		tokenID = token.Obj()
	}
	m.RegisterFinalization(d, target.Obj(), held, tokenID)
	return vm.Undef(), nil
}

// finalizationUnregister is FinalizationRegistry.prototype.unregister, which
// reports whether it dropped a registration.
func finalizationUnregister(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Check the receiver and the token, then drop its registrations.
	d, err := finalizationData(m, this, "unregister")
	if err != nil {
		return vm.Undef(), err
	}
	token := vm.Arg(args, 0)
	if err := weakKey(m, token, "as unregister token"); err != nil {
		return vm.Undef(), err
	}
	return vm.BoolVal(d.Unregister(token.Obj())), nil
}
