package engine

import "github.com/aperturerobotics/isojs/vm"

// boolean.go ports psychoscript's Boolean (builtins/object.rs): a
// constructor that refuses new, since there are no Boolean wrapper objects
// but in standard JavaScript, and Boolean.prototype's toString and valueOf,
// which accept only a boolean receiver.

// installBoolean defines Boolean and its prototype methods.
func installBoolean(v *vm.Vm) {
	bp := v.Realm.BooleanProto
	v.Ctor("Boolean", 1, booleanCtor, bp, vm.UndefValue())
	v.Methods(bp, []vm.MethodSpec{
		{Name: "toString", Length: 0, Fn: booleanToString},
		{Name: "valueOf", Length: 0, Fn: booleanValueOf},
	})
}

// booleanCtor is Boolean(value), the value's truthiness.
func booleanCtor(v *vm.Vm, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	val := vm.BoolValue(v.Truthy(vm.Arg(args, 0)))
	switch {
	case this.Kind != vm.KindUninit:
		return val, nil
	case v.Standard():
		return v.Wrap(val), nil
	}
	return vm.UndefValue(), v.ThrowTypeError("new Boolean(...) is not supported; call Boolean(...) without new instead.")
}

// thisBool is the boolean receiver of a Boolean.prototype method.
func thisBool(v *vm.Vm, this vm.Value) (bool, error) {
	this = v.Unwrap(this)
	if this.Kind != vm.KindBool {
		return false, v.ThrowTypeError("Boolean.prototype method called on an incompatible receiver")
	}
	return this.Bool, nil
}

// booleanToString is Boolean.prototype.toString.
func booleanToString(v *vm.Vm, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	b, err := thisBool(v, this)
	if err != nil {
		return vm.UndefValue(), err
	}
	if b {
		return v.StrVal("true"), nil
	}
	return v.StrVal("false"), nil
}

// booleanValueOf is Boolean.prototype.valueOf.
func booleanValueOf(v *vm.Vm, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	b, err := thisBool(v, this)
	if err != nil {
		return vm.UndefValue(), err
	}
	return vm.BoolValue(b), nil
}
