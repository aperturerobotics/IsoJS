package engine

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strconv"
	"strings"
	"time"

	"github.com/aperturerobotics/isojs/vm"
)

func installExtendedBuiltins(v *vm.Vm, setGlobal func(string, vm.Value)) {
	installObjectProto(v, setGlobal)
	installFunctionProto(v)
	installNumberAndBoolProto(v)
	installMathExtras(v)
	installDateInstances(v, setGlobal)
	installErrorProto(v)
	installWeakMap(v, setGlobal)
}

func installObjectProto(v *vm.Vm, _ func(string, vm.Value)) {
	op := v.Realm.ObjectProto
	v.DefineHidden(op, v.Atoms.Intern("hasOwnProperty"), v.NewNativeFunc("hasOwnProperty", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		if this.Kind != vm.KindObj || len(args) == 0 {
			return vm.Ok(vm.BoolValue(false))
		}
		k, _ := vmInst.ToString(args[0])
		obj := vmInst.Heap.Get(this.Obj)
		if obj.Kind == vm.ObjArray {
			if idx, err := strconv.Atoi(k); err == nil && idx >= 0 && idx < len(obj.Items) {
				return vm.Ok(vm.BoolValue(true))
			}
		}
		_, ok := obj.Props.Get(vmInst.Atoms.Intern(k))
		return vm.Ok(vm.BoolValue(ok))
	}))
	v.DefineHidden(op, v.Atoms.Intern("toString"), v.NewNativeFunc("toString", func(vmInst *vm.Vm, this vm.Value, _ []vm.Value) vm.Res {
		switch this.Kind {
		case vm.KindUndef, vm.KindUninit:
			return vm.Ok(vmInst.StrVal("[object Undefined]"))
		case vm.KindNull:
			return vm.Ok(vmInst.StrVal("[object Null]"))
		case vm.KindBool:
			return vm.Ok(vmInst.StrVal("[object Boolean]"))
		case vm.KindNum:
			return vm.Ok(vmInst.StrVal("[object Number]"))
		case vm.KindStr:
			return vm.Ok(vmInst.StrVal("[object String]"))
		case vm.KindObj:
			obj := vmInst.Heap.Get(this.Obj)
			switch obj.Kind {
			case vm.ObjArray:
				return vm.Ok(vmInst.StrVal("[object Array]"))
			case vm.ObjClosure, vm.ObjNative, vm.ObjBound:
				return vm.Ok(vmInst.StrVal("[object Function]"))
			case vm.ObjMap:
				return vm.Ok(vmInst.StrVal("[object Map]"))
			case vm.ObjSet:
				return vm.Ok(vmInst.StrVal("[object Set]"))
			case vm.ObjPromise:
				return vm.Ok(vmInst.StrVal("[object Promise]"))
			case vm.ObjBytes:
				return vm.Ok(vmInst.StrVal("[object Uint8Array]"))
			default:
				if obj.Failure != nil {
					return vm.Ok(vmInst.StrVal("[object Error]"))
				}
				return vm.Ok(vmInst.StrVal("[object Object]"))
			}
		default:
			return vm.Ok(vmInst.StrVal("[object Object]"))
		}
	}))

	// Extend Object global with prototype, getOwnPropertyNames, getPrototypeOf, create.
	if objGlobal, ok := v.GlobalMap[v.Atoms.Intern("Object")]; ok && objGlobal.Kind == vm.KindObj {
		v.DefineHidden(objGlobal.Obj, v.Names.Prototype, vm.ObjValue(op))
		v.DefineHidden(op, v.Names.Constructor, objGlobal)
		v.Define(objGlobal.Obj, v.Atoms.Intern("getOwnPropertyNames"), v.NewNativeFunc("getOwnPropertyNames", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
			if len(args) == 0 || args[0].Kind != vm.KindObj {
				return vm.Ok(vmInst.NewArray(nil))
			}
			obj := vmInst.Heap.Get(args[0].Obj)
			out := make([]vm.Value, 0, len(obj.Items)+len(obj.Props.List))
			for i := range obj.Items {
				out = append(out, vmInst.StrVal(strconv.Itoa(i)))
			}
			for _, p := range obj.Props.List {
				out = append(out, vmInst.StrVal(vmInst.Atoms.Text(p.Key)))
			}
			return vm.Ok(vmInst.NewArray(out))
		}))
		v.Define(objGlobal.Obj, v.Atoms.Intern("getPrototypeOf"), v.NewNativeFunc("getPrototypeOf", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
			if len(args) == 0 || args[0].Kind != vm.KindObj {
				return vm.Ok(vm.NullValue())
			}
			proto := vmInst.Heap.Get(args[0].Obj).Proto
			if proto == vm.NoID {
				return vm.Ok(vm.NullValue())
			}
			return vm.Ok(vm.ObjValue(proto))
		}))
		v.Define(objGlobal.Obj, v.Atoms.Intern("create"), v.NewNativeFunc("create", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
			proto := vm.NoID
			if len(args) > 0 && args[0].Kind == vm.KindObj {
				proto = args[0].Obj
			}
			id := vmInst.Alloc(vm.NewObj(proto, vm.ObjOrdinary))
			return vm.Ok(vm.ObjValue(id))
		}))
	}
}

func installFunctionProto(v *vm.Vm) {
	fp := v.Realm.FunctionProto
	v.DefineHidden(fp, v.Atoms.Intern("call"), v.NewNativeFunc("call", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		if !vmInst.IsCallable(this) {
			return vm.ErrRes(vmInst.TypeError("Function.prototype.call called on non-function"))
		}
		var recv vm.Value = vm.UndefValue()
		var callArgs []vm.Value
		if len(args) > 0 {
			recv = args[0]
			callArgs = args[1:]
		}
		return vmInst.Call(this, recv, callArgs)
	}))
	v.DefineHidden(fp, v.Atoms.Intern("apply"), v.NewNativeFunc("apply", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		if !vmInst.IsCallable(this) {
			return vm.ErrRes(vmInst.TypeError("Function.prototype.apply called on non-function"))
		}
		var recv vm.Value = vm.UndefValue()
		var callArgs []vm.Value
		if len(args) > 0 {
			recv = args[0]
		}
		if len(args) > 1 && args[1].Kind == vm.KindObj {
			callArgs = vmInst.Heap.Get(args[1].Obj).Items
		}
		return vmInst.Call(this, recv, callArgs)
	}))
	v.DefineHidden(fp, v.Atoms.Intern("bind"), v.NewNativeFunc("bind", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		if !vmInst.IsCallable(this) {
			return vm.ErrRes(vmInst.TypeError("Function.prototype.bind called on non-function"))
		}
		boundThis := vm.UndefValue()
		var boundArgs []vm.Value
		if len(args) > 0 {
			boundThis = args[0]
			if len(args) > 1 {
				boundArgs = append([]vm.Value(nil), args[1:]...)
			}
		}
		obj := vm.NewObj(vmInst.Realm.FunctionProto, vm.ObjBound)
		obj.Bound = &vm.BoundData{
			Target: this,
			This:   boundThis,
			Args:   boundArgs,
		}
		return vm.Ok(vm.ObjValue(vmInst.Alloc(obj)))
	}))
}

func installNumberAndBoolProto(v *vm.Vm) {
	np := v.Realm.NumberProto
	v.DefineHidden(np, v.Atoms.Intern("toString"), v.NewNativeFunc("toString", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		n, _ := vmInst.ToNumber(this)
		radix := 10
		if len(args) > 0 && args[0].Kind != vm.KindUndef {
			r, _ := vmInst.ToNumber(args[0])
			radix = int(r)
		}
		if radix < 2 || radix > 36 {
			return vm.ErrRes(vmInst.RangeError("toString() radix must be between 2 and 36"))
		}
		if math.IsNaN(n) {
			return vm.Ok(vmInst.StrVal("NaN"))
		}
		if math.IsInf(n, 1) {
			return vm.Ok(vmInst.StrVal("Infinity"))
		}
		if math.IsInf(n, -1) {
			return vm.Ok(vmInst.StrVal("-Infinity"))
		}
		if radix == 10 {
			return vm.Ok(vmInst.StrVal(strconv.FormatFloat(n, 'g', -1, 64)))
		}
		// Base-N formatting for integer and fractional parts (e.g. Math.random().toString(36)).
		neg := n < 0
		if neg {
			n = -n
		}
		intPart := math.Floor(n)
		fracPart := n - intPart
		var sb strings.Builder
		if neg {
			sb.WriteByte('-')
		}
		if intPart <= float64(math.MaxInt64) {
			sb.WriteString(strconv.FormatInt(int64(intPart), radix))
		} else {
			sb.WriteString(strconv.FormatFloat(intPart, 'f', 0, 64))
		}
		if fracPart > 0 {
			sb.WriteByte('.')
			const digits = "0123456789abcdefghijklmnopqrstuvwxyz"
			for i := 0; i < 12 && fracPart > 0; i++ {
				fracPart *= float64(radix)
				d := int(fracPart)
				if d >= radix {
					d = radix - 1
				}
				sb.WriteByte(digits[d])
				fracPart -= float64(d)
			}
		}
		return vm.Ok(vmInst.StrVal(sb.String()))
	}))
	v.DefineHidden(np, v.Atoms.Intern("toFixed"), v.NewNativeFunc("toFixed", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		n, _ := vmInst.ToNumber(this)
		prec := 0
		if len(args) > 0 && args[0].Kind != vm.KindUndef {
			p, _ := vmInst.ToNumber(args[0])
			prec = int(p)
		}
		if prec < 0 || prec > 100 {
			return vm.ErrRes(vmInst.RangeError("toFixed() digits argument must be between 0 and 100"))
		}
		return vm.Ok(vmInst.StrVal(strconv.FormatFloat(n, 'f', prec, 64)))
	}))

	bp := v.Realm.BooleanProto
	v.DefineHidden(bp, v.Atoms.Intern("toString"), v.NewNativeFunc("toString", func(vmInst *vm.Vm, this vm.Value, _ []vm.Value) vm.Res {
		if this.Bool {
			return vm.Ok(vmInst.StrVal("true"))
		}
		return vm.Ok(vmInst.StrVal("false"))
	}))
}

func installMathExtras(v *vm.Vm) {
	mathGlobal, ok := v.GlobalMap[v.Atoms.Intern("Math")]
	if !ok || mathGlobal.Kind != vm.KindObj {
		return
	}
	id := mathGlobal.Obj
	v.Define(id, v.Atoms.Intern("random"), v.NewNativeFunc("random", func(_ *vm.Vm, _ vm.Value, _ []vm.Value) vm.Res {
		return vm.Ok(vm.NumValue(rand.Float64()))
	}))
	unary := func(name string, fn func(float64) float64) {
		v.Define(id, v.Atoms.Intern(name), v.NewNativeFunc(name, func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
			if len(args) == 0 {
				return vm.Ok(vm.NumValue(math.NaN()))
			}
			n, _ := vmInst.ToNumber(args[0])
			return vm.Ok(vm.NumValue(fn(n)))
		}))
	}
	unary("trunc", math.Trunc)
	unary("log", math.Log)
	unary("log2", math.Log2)
	unary("log10", math.Log10)
	unary("exp", math.Exp)
	unary("sin", math.Sin)
	unary("cos", math.Cos)
	unary("tan", math.Tan)
	unary("sign", func(x float64) float64 {
		if math.IsNaN(x) || x == 0 {
			return x
		}
		if x > 0 {
			return 1
		}
		return -1
	})
	v.Define(id, v.Atoms.Intern("imul"), v.NewNativeFunc("imul", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		if len(args) < 2 {
			return vm.Ok(vm.NumValue(0))
		}
		a, _ := vmInst.ToNumber(args[0])
		b, _ := vmInst.ToNumber(args[1])
		return vm.Ok(vm.NumValue(float64(int32(uint32(int64(a)) * uint32(int64(b))))))
	}))
}

func installDateInstances(v *vm.Vm, setGlobal func(string, vm.Value)) {
	dateProto := v.NewObject()
	msAtom := v.Atoms.Intern("__date_ms")
	v.DefineHidden(dateProto, v.Atoms.Intern("getTime"), v.NewNativeFunc("getTime", func(vmInst *vm.Vm, this vm.Value, _ []vm.Value) vm.Res {
		if this.Kind != vm.KindObj {
			return vm.Ok(vm.NumValue(math.NaN()))
		}
		if p, ok := vmInst.Heap.Get(this.Obj).Props.Get(msAtom); ok {
			return vm.Ok(p.Value)
		}
		return vm.Ok(vm.NumValue(math.NaN()))
	}))
	v.DefineHidden(dateProto, v.Atoms.Intern("valueOf"), v.NewNativeFunc("valueOf", func(vmInst *vm.Vm, this vm.Value, _ []vm.Value) vm.Res {
		if this.Kind != vm.KindObj {
			return vm.Ok(vm.NumValue(math.NaN()))
		}
		if p, ok := vmInst.Heap.Get(this.Obj).Props.Get(msAtom); ok {
			return vm.Ok(p.Value)
		}
		return vm.Ok(vm.NumValue(math.NaN()))
	}))
	v.DefineHidden(dateProto, v.Atoms.Intern("toISOString"), v.NewNativeFunc("toISOString", func(vmInst *vm.Vm, this vm.Value, _ []vm.Value) vm.Res {
		if this.Kind != vm.KindObj {
			return vm.ErrRes(vmInst.TypeError("this is not a Date object"))
		}
		p, ok := vmInst.Heap.Get(this.Obj).Props.Get(msAtom)
		if !ok || p.Value.Kind != vm.KindNum || math.IsNaN(p.Value.Num) {
			return vm.ErrRes(vmInst.RangeError("Invalid time value"))
		}
		t := time.UnixMilli(int64(p.Value.Num)).UTC()
		return vm.Ok(vmInst.StrVal(t.Format("2006-01-02T15:04:05.000Z")))
	}))
	v.DefineHidden(dateProto, v.Atoms.Intern("toString"), v.NewNativeFunc("toString", func(vmInst *vm.Vm, this vm.Value, _ []vm.Value) vm.Res {
		if this.Kind != vm.KindObj {
			return vm.Ok(vmInst.StrVal("Invalid Date"))
		}
		p, ok := vmInst.Heap.Get(this.Obj).Props.Get(msAtom)
		if !ok || p.Value.Kind != vm.KindNum || math.IsNaN(p.Value.Num) {
			return vm.Ok(vmInst.StrVal("Invalid Date"))
		}
		return vm.Ok(vmInst.StrVal(time.UnixMilli(int64(p.Value.Num)).UTC().Format(time.RFC3339)))
	}))

	dateCtor := v.NewNativeFunc("Date", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		// Called without `new`: return current timestamp string.
		if this.Kind != vm.KindUninit {
			return vm.Ok(vmInst.StrVal(time.Now().UTC().Format(time.RFC3339)))
		}
		var ms float64
		if len(args) == 0 {
			ms = float64(time.Now().UnixMilli())
		} else if args[0].Kind == vm.KindNum {
			ms = args[0].Num
		} else if args[0].Kind == vm.KindStr {
			s := vmInst.Text(args[0].Str)
			if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
				ms = float64(t.UnixMilli())
			} else if t, err := time.Parse(time.RFC3339, s); err == nil {
				ms = float64(t.UnixMilli())
			} else {
				ms = math.NaN()
			}
		} else {
			n, _ := vmInst.ToNumber(args[0])
			ms = n
		}
		id := vmInst.Alloc(vm.NewObj(dateProto, vm.ObjOrdinary))
		vmInst.DefineHidden(id, msAtom, vm.NumValue(ms))
		return vm.Ok(vm.ObjValue(id))
	})
	v.Heap.Get(dateCtor.Obj).Flags |= vm.FlagConstructor
	v.DefineHidden(dateCtor.Obj, v.Names.Prototype, vm.ObjValue(dateProto))
	v.DefineHidden(dateProto, v.Names.Constructor, dateCtor)
	v.Define(dateCtor.Obj, v.Atoms.Intern("now"), v.NewNativeFunc("now", func(_ *vm.Vm, _ vm.Value, _ []vm.Value) vm.Res {
		return vm.Ok(vm.NumValue(float64(time.Now().UnixMilli())))
	}))
	setGlobal("Date", dateCtor)
}

func installErrorProto(v *vm.Vm) {
	ep := v.Realm.ErrorProto
	v.DefineHidden(ep, v.Atoms.Intern("toString"), v.NewNativeFunc("toString", func(vmInst *vm.Vm, this vm.Value, _ []vm.Value) vm.Res {
		if this.Kind != vm.KindObj {
			return vm.Ok(vmInst.StrVal("Error"))
		}
		obj := vmInst.Heap.Get(this.Obj)
		if obj.Failure != nil {
			name := "Error"
			if np, ok := obj.Props.Get(vmInst.Names.Name); ok && np.Value.Kind == vm.KindStr {
				name = vmInst.Text(np.Value.Str)
			}
			if obj.Failure.Message == "" {
				return vm.Ok(vmInst.StrVal(name))
			}
			return vm.Ok(vmInst.StrVal(fmt.Sprintf("%s: %s", name, obj.Failure.Message)))
		}
		name := "Error"
		if np, ok := obj.Props.Get(vmInst.Names.Name); ok && np.Value.Kind != vm.KindUndef {
			name, _ = vmInst.ToString(np.Value)
		}
		msg := ""
		if mp, ok := obj.Props.Get(vmInst.Names.Message); ok && mp.Value.Kind != vm.KindUndef {
			msg, _ = vmInst.ToString(mp.Value)
		}
		if msg == "" {
			return vm.Ok(vmInst.StrVal(name))
		}
		return vm.Ok(vmInst.StrVal(name + ": " + msg))
	}))
}

func installWeakMap(v *vm.Vm, setGlobal func(string, vm.Value)) {
	wmProto := v.NewObject()
	wmCtor := v.NewNativeFunc("WeakMap", func(vmInst *vm.Vm, _ vm.Value, _ []vm.Value) vm.Res {
		id := vmInst.Alloc(vm.NewObj(wmProto, vm.ObjOrdinary))
		data := make(map[vm.Id]vm.Value)
		vmInst.DefineHidden(id, vmInst.Atoms.Intern("get"), vmInst.NewNativeFunc("get", func(_ *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
			if len(args) == 0 || args[0].Kind != vm.KindObj {
				return vm.Ok(vm.UndefValue())
			}
			if val, ok := data[args[0].Obj]; ok {
				return vm.Ok(val)
			}
			return vm.Ok(vm.UndefValue())
		}))
		vmInst.DefineHidden(id, vmInst.Atoms.Intern("has"), vmInst.NewNativeFunc("has", func(_ *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
			if len(args) == 0 || args[0].Kind != vm.KindObj {
				return vm.Ok(vm.BoolValue(false))
			}
			_, ok := data[args[0].Obj]
			return vm.Ok(vm.BoolValue(ok))
		}))
		vmInst.DefineHidden(id, vmInst.Atoms.Intern("set"), vmInst.NewNativeFunc("set", func(vm2 *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
			if len(args) < 2 || args[0].Kind != vm.KindObj {
				return vm.ErrRes(vm2.TypeError("Invalid value used as weak map key"))
			}
			data[args[0].Obj] = args[1]
			return vm.Ok(this)
		}))
		vmInst.DefineHidden(id, vmInst.Atoms.Intern("delete"), vmInst.NewNativeFunc("delete", func(_ *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
			if len(args) == 0 || args[0].Kind != vm.KindObj {
				return vm.Ok(vm.BoolValue(false))
			}
			_, ok := data[args[0].Obj]
			delete(data, args[0].Obj)
			return vm.Ok(vm.BoolValue(ok))
		}))
		return vm.Ok(vm.ObjValue(id))
	})
	v.Heap.Get(wmCtor.Obj).Flags |= vm.FlagConstructor
	v.DefineHidden(wmCtor.Obj, v.Names.Prototype, vm.ObjValue(wmProto))
	v.DefineHidden(wmProto, v.Names.Constructor, wmCtor)
	setGlobal("WeakMap", wmCtor)
}
