package object

import (
	"math"
	"slices"
	"strconv"

	jsvm "github.com/aperturerobotics/isojs/vm"
)

// function.go installs Function and Function.prototype on the live VM, ported
// from psychoscript's builtins/object.rs (the Function section). The realm
// already made Function.prototype a native that returns undefined.

// restrictedMsg is the error the caller and arguments accessors throw.
const restrictedMsg = "'caller' and 'arguments' are restricted function properties and cannot be accessed in this context."

// InstallFunction defines Function.prototype's methods and restricted
// accessors, then the Function constructor, in psychoscript's order.
func InstallFunction(v *jsvm.Vm) {
	// The methods come first, after the virtual length and name.
	fp := v.Realm.FunctionProto
	v.Method(fp, "toString", 0, liveFunctionToString)
	v.Realm.FunctionCall = v.Method(fp, "call", 1, liveFunctionCall).Obj()
	v.Realm.FunctionApply = v.Method(fp, "apply", 2, liveFunctionApply).Obj()
	v.BorrowArgs(v.Method(fp, "bind", 1, FunctionBind))

	// Functions have no caller or arguments of their own: both halves of
	// each accessor throw.
	for _, key := range []string{"caller", "arguments"} {
		get := v.NativeFunction("get "+key, 0, liveRestricted, jsvm.UndefValue())
		set := v.NativeFunction("set "+key, 1, liveRestricted, jsvm.UndefValue())
		v.Heap.Get(get.Obj()).Flags |= jsvm.FlagRestricted
		v.Heap.Get(set.Obj()).Flags |= jsvm.FlagRestricted
		_ = v.DefineOwnProperty(fp, v.Atoms.Intern(key), jsvm.Descriptor{
			Get:    get,
			Set:    set,
			HasGet: true, HasSet: true, HasEnumerable: true,
			Configurable: true, HasConfigurable: true,
		})
	}

	// Function itself only throws: programs cannot compile text at run time.
	v.Ctor("Function", 1, liveFunctionCtor, fp, jsvm.UndefValue())
}

// liveFunctionCtor is Function(...) and new Function(...).
func liveFunctionCtor(v *jsvm.Vm, _ jsvm.Value, _ []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	return jsvm.UndefValue(), v.ThrowTypeError("The Function constructor is not supported; write the function inline.")
}

// liveRestricted is each half of Function.prototype's caller and arguments.
func liveRestricted(v *jsvm.Vm, _ jsvm.Value, _ []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	return jsvm.UndefValue(), v.ThrowTypeError(restrictedMsg)
}

// functionReceiver checks that the receiver of Function.prototype.method is
// callable.
func functionReceiver(v *jsvm.Vm, this jsvm.Value, method string) error {
	if v.IsCallable(this) {
		return nil
	}
	return v.ThrowTypeError("Function.prototype." + method + " called on incompatible receiver " + v.DescribeValue(this) + ".")
}

// liveFunctionToString is Function.prototype.toString.
func liveFunctionToString(v *jsvm.Vm, this jsvm.Value, _ []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	if err := functionReceiver(v, this, "toString"); err != nil {
		return jsvm.UndefValue(), err
	}
	text, err := v.FuncText(this.Obj())
	if err != nil {
		return jsvm.UndefValue(), err
	}
	return v.StrVal(text), nil
}

// liveFunctionCall is Function.prototype.call. It and apply hand the call on
// through InvokeAsBuiltin, as psychoscript's invoke does.
func liveFunctionCall(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	if err := functionReceiver(v, this, "call"); err != nil {
		return jsvm.UndefValue(), err
	}
	var rest []jsvm.Value
	if len(args) > 1 {
		rest = args[1:]
	}
	return v.InvokeAsBuiltin(this, liveArg(args, 0), rest)
}

// liveFunctionApply is Function.prototype.apply: undefined or null passes no
// arguments, an object is read as an array-like list, and anything else
// throws.
func liveFunctionApply(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	if err := functionReceiver(v, this, "apply"); err != nil {
		return jsvm.UndefValue(), err
	}
	var list []jsvm.Value
	switch a := liveArg(args, 1); a.Kind {
	case jsvm.KindUndef, jsvm.KindNull:
	case jsvm.KindObj:
		// A borrowing native keeps no reference to its arguments once it
		// returns, so its list is a pooled scratch list.
		if v.BorrowsArgs(this) {
			l := jsvm.TakeValues()
			list, err := applyList(v, a.Obj(), *l)
			if err != nil {
				return jsvm.UndefValue(), err
			}
			r, err := v.InvokeAsBuiltin(this, liveArg(args, 0), list)
			*l = list[:0]
			jsvm.PutValues(l)
			return r, err
		}

		var err error
		if list, err = applyList(v, a.Obj(), nil); err != nil {
			return jsvm.UndefValue(), err
		}
	default:
		return jsvm.UndefValue(), v.ThrowTypeError("Function.prototype.apply expects an array-like argument list.")
	}
	return v.InvokeAsBuiltin(this, liveArg(args, 0), list)
}

// applyList reads object id as apply's argument list: an array's items with
// holes as undefined, or else length, as an integer clamped to the array
// limit, and then each index through any getters. It appends to out[:0],
// reusing out's storage, and returns the list.
func applyList(v *jsvm.Vm, id jsvm.Id, out []jsvm.Value) ([]jsvm.Value, error) {
	// An array is read directly, a sparse one made dense first.
	if o := v.Heap.Get(id); o.Kind == jsvm.ObjArray {
		if err := v.Densify(id); err != nil {
			return nil, err
		}
		o = v.Heap.Get(id)
		out = slices.Grow(out[:0], len(o.Items))
		for _, it := range o.Items {
			if it.IsUninit() {
				it = jsvm.UndefValue()
			}
			out = append(out, it)
		}
		return out, nil
	}

	// Any other object gives length elements.
	lv, err := v.Get(id, v.Names.Length)
	if err != nil {
		return nil, err
	}
	n, err := v.ToNumber(lv)
	if err != nil {
		return nil, err
	}
	if math.IsNaN(n) {
		n = 0
	}
	n = min(max(math.Trunc(n), 0), float64(v.MaxArrayLength()))

	// Each index is read through any getter, in order.
	out = slices.Grow(out[:0], int(n))
	for i := range int(n) {
		key, ok := v.Atoms.LookupIndex(i)
		if !ok {
			key = v.Atoms.Intern(strconv.Itoa(i))
		}
		it, err := v.Get(id, key)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, nil
}

// FunctionBind is Function.prototype.bind, ported from psychoscript's
// function_bind: the bound function is named "bound <name>" and its length
// is the target's less the bound arguments, at least 0, both read through
// any getters on the target.
func FunctionBind(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// Only a function binds. Take the receiver and a copy of the bound
	// arguments before the length and name reads, whose getters may reuse
	// the borrowed argument slots.
	if err := functionReceiver(v, this, "bind"); err != nil {
		return jsvm.UndefValue(), err
	}
	boundThis := liveArg(args, 0)
	var boundArgs []jsvm.Value
	if len(args) > 1 {
		boundArgs = append([]jsvm.Value(nil), args[1:]...)
	}

	// Read the target's length and name.
	lv, err := v.Get(this.Obj(), v.Names.Length)
	if err != nil {
		return jsvm.UndefValue(), err
	}
	nv, err := v.Get(this.Obj(), v.Names.Name)
	if err != nil {
		return jsvm.UndefValue(), err
	}

	// An infinite length stays; any other number less the bound arguments
	// is truncated and at least 0, and a non-number gives 0.
	length := 0.0
	if lv.Kind == jsvm.KindNum {
		switch {
		case math.IsInf(lv.Num, 1):
			length = lv.Num
		case !math.IsNaN(lv.Num) && !math.IsInf(lv.Num, -1):
			length = max(math.Trunc(lv.Num)-float64(len(boundArgs)), 0)
		}
	}
	name := "bound "
	if nv.Kind == jsvm.KindStr {
		name += v.Text(nv.Str())
	}

	// The bound function holds its length and name as read-only, hidden
	// properties.
	obj := jsvm.NewObj(v.Realm.FunctionProto, jsvm.ObjBound)
	obj.SetBound(&jsvm.BoundData{Target: this, This: boundThis, Args: boundArgs})
	obj.Props.PushNew(v.Names.Length, jsvm.NumValue(length), jsvm.PropConfigurable)
	obj.Props.PushNew(v.Names.Name, v.StrVal(name), jsvm.PropConfigurable)
	return jsvm.ObjValue(v.Alloc(obj)), nil
}

// liveArg returns args[i], or undefined when fewer were passed.
func liveArg(args []jsvm.Value, i int) jsvm.Value {
	if i < len(args) {
		return args[i]
	}
	return jsvm.UndefValue()
}
