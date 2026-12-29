package engine

import (
	"slices"
	"strconv"

	"github.com/aperturerobotics/isojs/vm"
)

// reflectMethods are Reflect's methods that work on an object, in the order
// newReflect defines them. Each is given the object and the arguments, the
// object included.
var reflectMethods = []struct {
	name   string
	length int
	fn     func(v *vm.Vm, target vm.Id, args []vm.Value) (vm.Value, error)
}{
	{"ownKeys", 1, reflectOwnKeys},
	{"get", 2, reflectGet},
	{"set", 3, reflectSet},
	{"has", 2, reflectHas},
	{"deleteProperty", 2, reflectDelete},
	{"defineProperty", 3, reflectDefine},
	{"getOwnPropertyDescriptor", 2, reflectDescribe},
	{"getPrototypeOf", 1, reflectPrototype},
	{"isExtensible", 1, reflectIsExtensible},
	{"preventExtensions", 1, reflectPreventExtensions},
}

// newReflect allocates the Reflect object. setPrototypeOf is absent, as
// Object.setPrototypeOf is.
func newReflect(v *vm.Vm) vm.Value {
	// The object methods share the check of their target.
	id := v.NewObject()
	for _, m := range reflectMethods {
		fn := v.BorrowArgs(v.Method(id, m.name, m.length, func(v *vm.Vm, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
			target := vm.Arg(args, 0)
			if target.Kind != vm.KindObj {
				return vm.UndefValue(), v.ThrowTypeError("Reflect." + m.name + " called on non-object.")
			}
			return m.fn(v, target.Obj(), args)
		}))
		if m.name == "get" {
			v.SetFast(fn, reflectGetFast)
		}
	}

	// The two that call a function check it themselves.
	v.BorrowArgs(v.Method(id, "apply", 3, reflectApply))
	v.BorrowArgs(v.Method(id, "construct", 2, reflectConstruct))
	return vm.ObjValue(id)
}

// reflectOwnKeys lists every own key, symbols last.
func reflectOwnKeys(v *vm.Vm, target vm.Id, _ []vm.Value) (vm.Value, error) {
	keys, err := v.ListKeys(nil, target, true)
	if err != nil {
		return vm.UndefValue(), err
	}
	out := v.NewItems(len(keys))
	for i, k := range keys {
		out[i] = v.KeyValue(k)
	}
	return v.NewArray(out), nil
}

// reflectGetFast handles Reflect.get(target, key, receiver) without host-call
// overhead when target and its prototype chain are ordinary objects and key is
// an interned string naming a plain data property or absent property.
func reflectGetFast(v *vm.Vm, _ vm.Value, args []vm.Value, out *vm.Value) bool {
	// Accept an object target and an already-interned string key.
	if len(args) < 2 || args[0].Kind != vm.KindObj || args[1].Kind != vm.KindStr {
		return false
	}
	key, ok := v.KeyAtomFast(args[1].Str())
	if !ok {
		return false
	}

	// Walk ordinary objects up the prototype chain, deferring accessors or
	// exotic objects to reflectGet.
	for cur := args[0].Obj(); cur != vm.NoID; {
		o := v.Heap.Get(cur)
		if o.Kind != vm.ObjOrdinary {
			return false
		}
		if i := o.Props.Find(key); i >= 0 {
			p := &o.Props.List[i]
			if p.IsAccessor() {
				return false
			}
			*out = p.Value
			return true
		}
		cur = o.Proto
	}
	*out = vm.UndefValue()
	return true
}

// reflectGet reads a property for the receiver, the target by default.
func reflectGet(v *vm.Vm, target vm.Id, args []vm.Value) (vm.Value, error) {
	keyArg, recv := vm.Arg(args, 1), receiver(args, 2)
	key, err := v.KeyOf(keyArg)
	if err != nil {
		return vm.UndefValue(), err
	}
	return v.GetFor(target, key, recv)
}

// reflectSet writes a property for the receiver, the target by default, and
// reports whether the write was taken.
func reflectSet(v *vm.Vm, target vm.Id, args []vm.Value) (vm.Value, error) {
	// Copy borrowed arguments before KeyOf may invoke JavaScript.
	keyArg, val, recv := vm.Arg(args, 1), vm.Arg(args, 2), receiver(args, 3)
	key, err := v.KeyOf(keyArg)
	if err != nil {
		return vm.UndefValue(), err
	}
	ok, err := v.SetFor(target, key, val, recv)
	return vm.BoolValue(ok), err
}

// receiver is argument i, or the target when the call has none.
func receiver(args []vm.Value, i int) vm.Value {
	if len(args) > i {
		return args[i]
	}
	return args[0]
}

// reflectHas is the in operator.
func reflectHas(v *vm.Vm, target vm.Id, args []vm.Value) (vm.Value, error) {
	key, err := v.KeyOf(vm.Arg(args, 1))
	if err != nil {
		return vm.UndefValue(), err
	}
	ok, err := v.Has(target, key)
	return vm.BoolValue(ok), err
}

// reflectDelete deletes a property and reports whether it is gone.
func reflectDelete(v *vm.Vm, target vm.Id, args []vm.Value) (vm.Value, error) {
	key, err := v.KeyOf(vm.Arg(args, 1))
	if err != nil {
		return vm.UndefValue(), err
	}
	ok, err := v.DeleteFor(target, key)
	return vm.BoolValue(ok), err
}

// reflectDefine is Object.defineProperty reporting whether the target took
// the definition.
func reflectDefine(v *vm.Vm, target vm.Id, args []vm.Value) (vm.Value, error) {
	// Copy borrowed arguments before KeyOf or ToDescriptor may invoke JavaScript.
	keyArg, descArg := vm.Arg(args, 1), vm.Arg(args, 2)
	key, err := v.KeyOf(keyArg)
	if err != nil {
		return vm.UndefValue(), err
	}
	d, err := v.ToDescriptor(descArg)
	if err != nil {
		return vm.UndefValue(), err
	}

	// A refusal answers false, and any other failure throws.
	ok, err := v.DefineFor(target, key, d)
	return vm.BoolValue(ok), err
}

// reflectDescribe is Object.getOwnPropertyDescriptor.
func reflectDescribe(v *vm.Vm, target vm.Id, args []vm.Value) (vm.Value, error) {
	key, err := v.KeyOf(vm.Arg(args, 1))
	if err != nil {
		return vm.UndefValue(), err
	}
	s, ok, err := v.ExposeSlotFor(target, key)
	if err != nil || !ok {
		return vm.UndefValue(), err
	}
	return v.DescriptorObject(s), nil
}

// reflectPrototype is Object.getPrototypeOf.
func reflectPrototype(v *vm.Vm, target vm.Id, _ []vm.Value) (vm.Value, error) {
	p, err := v.ProtoFor(target)
	if err != nil || p == vm.NoID {
		return vm.NullValue(), err
	}
	return vm.ObjValue(p), nil
}

// reflectIsExtensible is Object.isExtensible.
func reflectIsExtensible(v *vm.Vm, target vm.Id, _ []vm.Value) (vm.Value, error) {
	ok, err := v.ExtensibleFor(target)
	return vm.BoolValue(ok), err
}

// reflectPreventExtensions is Object.preventExtensions reporting whether the
// target took it, which only a Proxy's trap refuses.
func reflectPreventExtensions(v *vm.Vm, target vm.Id, _ []vm.Value) (vm.Value, error) {
	ok, err := v.PreventFor(target)
	return vm.BoolValue(ok), err
}

// reflectApply calls a function with a receiver and a list of arguments.
func reflectApply(v *vm.Vm, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Copy borrowed arguments before argumentsList may invoke JavaScript.
	fn, thisArg, listArg := vm.Arg(args, 0), vm.Arg(args, 1), vm.Arg(args, 2)
	if !v.IsCallable(fn) {
		return vm.UndefValue(), v.ThrowTypeError("Reflect.apply called on non-function.")
	}
	list, err := argumentsList(v, listArg)
	if err != nil {
		return vm.UndefValue(), err
	}
	return v.Invoke(fn, thisArg, list)
}

// reflectConstruct is new on a list of arguments, for the new target the call
// gives or the constructor itself.
func reflectConstruct(v *vm.Vm, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Copy borrowed arguments before argumentsList may invoke JavaScript.
	f, listArg := vm.Arg(args, 0), vm.Arg(args, 1)
	nt := f
	if len(args) > 2 {
		nt = args[2]
	}
	for _, c := range [...]vm.Value{f, nt} {
		if !v.IsConstructor(c) {
			return vm.UndefValue(), v.ThrowTypeError("Reflect.construct called with " + v.DescribeValue(c) + ", which is not a constructor.")
		}
	}
	list, err := argumentsList(v, listArg)
	if err != nil {
		return vm.UndefValue(), err
	}
	return v.ConstructFor(f, nt, list)
}

// argumentsList reads list, an array or an array-like object, as a call's
// arguments, with undefined for a hole.
func argumentsList(v *vm.Vm, list vm.Value) ([]vm.Value, error) {
	// Take the length, which only an object has here.
	if list.Kind != vm.KindObj {
		return nil, v.ThrowTypeError("CreateListFromArrayLike called on non-object")
	}

	// Copy an array that holds every element, since reading it runs no code.
	id := list.Obj()
	if o := v.Heap.Get(id); o.Kind == vm.ObjArray && o.Flags&vm.FlagSparse == 0 &&
		len(o.Items) <= v.MaxArrayLength() && !v.HasOwnAccessor(id) &&
		!slices.ContainsFunc(o.Items, vm.Value.IsUninit) {
		return slices.Clone(o.Items), nil
	}

	// Read the length of any other list.
	length, err := v.Get(id, v.Names.Length)
	if err != nil {
		return nil, err
	}
	n, err := v.ToNumber(length)
	if err != nil {
		return nil, err
	}
	n = max(vm.ToInteger(n), 0)
	if n > float64(v.MaxArrayLength()) {
		return nil, v.ThrowRangeError("Invalid array length")
	}

	// Read each element.
	out := make([]vm.Value, int(n))
	for i := range out {
		if out[i], err = v.Get(list.Obj(), v.Atoms.Intern(strconv.Itoa(i))); err != nil {
			return nil, err
		}
	}
	return out, nil
}
