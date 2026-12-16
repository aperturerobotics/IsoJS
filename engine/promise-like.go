package engine

import (
	"github.com/aperturerobotics/isojs/vm"
)

// promise-like.go gives a sync-thenable host function's result hidden then,
// catch and finally, as psychoscript 0.9.0's promise_like does: a plain
// object result gets a shared prototype holding them, below
// Object.prototype. Each answers from a promise fulfilled with a copy of the
// object's own enumerable properties as they are at the call.

// promiseLike gives val the promise-like prototype when it is a plain object
// whose prototype is Object.prototype; any other value is returned as is.
func promiseLike(b *HostBoundary, val vm.Value) vm.Value {
	// Only a plain object below Object.prototype changes.
	v := b.v
	if val.Kind != vm.KindObj {
		return val
	}
	o := v.Obj(val.Obj)
	if o.Kind != vm.ObjOrdinary || o.Proto != v.Realm.ObjectProto {
		return val
	}
	o.Proto = b.promiseLikeProto()
	return val
}

// promiseLikeProto is the run's promise-like prototype, made on first use.
func (b *HostBoundary) promiseLikeProto() vm.Id {
	// Answer the made prototype, or make it with its hidden methods.
	v := b.v
	if b.promiseLike != vm.NoID {
		return b.promiseLike
	}
	id := v.NewObject()
	for _, m := range []struct {
		name   string
		length int
	}{{"then", 2}, {"catch", 1}, {"finally", 1}} {
		f := v.NativeFunction(m.name, m.length, promiseLikeMethod(m.name), vm.UndefValue())
		v.DefineHidden(id, v.Atoms.Intern(m.name), f)
	}
	b.promiseLike = id
	return id
}

// promiseLikeMethod is the then, catch or finally named name: it registers
// its reactions on a promise of the receiver's copy, whatever the program
// put on Promise.prototype, and returns the derived promise.
func promiseLikeMethod(name string) vm.HostFn {
	return func(m *vm.Vm, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
		// Copy the receiver's own enumerable properties into a fulfilled
		// promise.
		if this.Kind != vm.KindObj {
			return vm.UndefValue(), m.ThrowTypeError("Method called on a non-object")
		}
		cp := m.NewObject()
		for _, k := range m.OwnKeys(this.Obj) {
			val, err := m.Get(this.Obj, k)
			if err != nil {
				return vm.UndefValue(), err
			}
			m.Define(cp, k, val)
		}
		p := m.NewPromise()
		m.Fulfill(p, vm.ObjValue(cp))

		// Register the method's reaction on it.
		derived := m.NewPromise()
		first, second := argAt(args, 0), argAt(args, 1)
		r := vm.Reaction{Kind: vm.ReactionThen, OnFul: first, OnRej: second, Derived: derived}
		switch {
		case name == "catch":
			r.OnFul, r.OnRej = vm.UndefValue(), first
		case name == "finally" && m.IsCallable(first):
			r = vm.Reaction{Kind: vm.ReactionFinally, Cleanup: first, Derived: derived}
		case name == "finally":
			r = vm.Reaction{Kind: vm.ReactionResolve, Target: derived}
		}
		m.PerformThen(p, r)
		return vm.ObjValue(derived), nil
	}
}

// argAt is args[i], or undefined.
func argAt(args []vm.Value, i int) vm.Value {
	if i < len(args) {
		return args[i]
	}
	return vm.UndefValue()
}
