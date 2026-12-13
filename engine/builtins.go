package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/aperturerobotics/isojs/builtins/bigint"
	"github.com/aperturerobotics/isojs/builtins/bytes"
	"github.com/aperturerobotics/isojs/builtins/collections"
	"github.com/aperturerobotics/isojs/builtins/iterator"
	"github.com/aperturerobotics/isojs/builtins/uri"
	"github.com/aperturerobotics/isojs/vm"
)

// BuiltinsConfig configures standard built-in installation on a VM.
type BuiltinsConfig struct {
	Stdout         io.Writer
	Stderr         io.Writer
	OmitGlobalThis bool
}

// InstallBuiltins populates the standard JavaScript globals and prototypes on v.
func InstallBuiltins(v *vm.Vm, stdout io.Writer) {
	InstallBuiltinsWithConfig(v, BuiltinsConfig{Stdout: stdout})
}

// InstallBuiltinsWithConfig populates standard JS globals and prototypes on v
// with separate stdout/stderr writers and optional globalThis omission.
func InstallBuiltinsWithConfig(v *vm.Vm, cfg BuiltinsConfig) {
	stdout := cfg.Stdout
	if stdout == nil {
		stdout = os.Stdout
	}
	stderr := cfg.Stderr
	if stderr == nil {
		stderr = stdout
	}
	setGlobal := func(name string, val vm.Value) {
		a := v.Atoms.Intern(name)
		v.GlobalMap[a] = val
		for i, ga := range v.GlobalNames {
			if ga == a && i < len(v.Globals) {
				v.Globals[i] = val
			}
		}
	}

	// Primitive globals.
	setGlobal("undefined", vm.UndefValue())
	setGlobal("NaN", vm.NumValue(math.NaN()))
	setGlobal("Infinity", vm.NumValue(math.Inf(1)))

	// Global numeric / URI helpers.
	setGlobal("isNaN", v.NewNativeFunc("isNaN", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		if len(args) == 0 {
			return vm.Ok(vm.BoolValue(true))
		}
		n, err := vmInst.ToNumber(args[0])
		if err != nil {
			return vm.Ok(vm.BoolValue(true))
		}
		return vm.Ok(vm.BoolValue(math.IsNaN(n)))
	}))
	setGlobal("isFinite", v.NewNativeFunc("isFinite", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		if len(args) == 0 {
			return vm.Ok(vm.BoolValue(false))
		}
		n, err := vmInst.ToNumber(args[0])
		if err != nil {
			return vm.Ok(vm.BoolValue(false))
		}
		return vm.Ok(vm.BoolValue(!math.IsNaN(n) && !math.IsInf(n, 0)))
	}))
	setGlobal("parseInt", v.NewNativeFunc("parseInt", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		if len(args) == 0 {
			return vm.Ok(vm.NumValue(math.NaN()))
		}
		s, _ := vmInst.ToString(args[0])
		s = strings.TrimSpace(s)
		radix := 10
		if len(args) > 1 && args[1].Kind != vm.KindUndef {
			if r, err := vmInst.ToNumber(args[1]); err == nil && r != 0 {
				radix = int(r)
			}
		} else if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
			radix = 16
			s = s[2:]
		}
		if radix < 2 || radix > 36 {
			return vm.Ok(vm.NumValue(math.NaN()))
		}
		n, err := strconv.ParseInt(s, radix, 64)
		if err != nil {
			return vm.Ok(vm.NumValue(math.NaN()))
		}
		return vm.Ok(vm.NumValue(float64(n)))
	}))
	setGlobal("parseFloat", v.NewNativeFunc("parseFloat", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		if len(args) == 0 {
			return vm.Ok(vm.NumValue(math.NaN()))
		}
		s, _ := vmInst.ToString(args[0])
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil {
			return vm.Ok(vm.NumValue(math.NaN()))
		}
		return vm.Ok(vm.NumValue(f))
	}))
	// Standard VM-native built-in suites (URI, BigInt, Promise/Map/Set, TypedArrays/TextEncoder/TextDecoder, Iterator).
	uri.Setup(v)
	bigint.Setup(v)
	collections.Setup(v)
	bytes.Setup(v)
	iterator.Setup(v)

	// console.{log,info,warn,error}
	consoleID := v.NewObject()
	logFn := func(dst io.Writer, prefix string) vm.Value {
		return v.NewNativeFunc("log", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
			parts := make([]string, len(args))
			for i, a := range args {
				if a.Kind == vm.KindStr {
					parts[i] = vmInst.Text(a.Str)
				} else {
					parts[i] = FormatValue(vmInst, a)
				}
			}
			if prefix != "" {
				fmt.Fprintf(dst, "%s %s\n", prefix, strings.Join(parts, " "))
			} else {
				fmt.Fprintln(dst, strings.Join(parts, " "))
			}
			return vm.Ok(vm.UndefValue())
		})
	}
	v.Define(consoleID, v.Atoms.Intern("log"), logFn(stdout, ""))
	v.Define(consoleID, v.Atoms.Intern("info"), logFn(stdout, ""))
	v.Define(consoleID, v.Atoms.Intern("warn"), logFn(stderr, ""))
	v.Define(consoleID, v.Atoms.Intern("error"), logFn(stderr, ""))
	setGlobal("console", vm.ObjValue(consoleID))

	// Math
	installMath(v, setGlobal)

	// JSON
	installJSON(v, setGlobal)

	// Object, Array, String, Function, Number, Boolean, Date, RegExp, Errors, WeakMap
	installObject(v, setGlobal)
	installArray(v, setGlobal)
	installString(v, setGlobal)
	installNumber(v, setGlobal)
	installErrors(v, setGlobal)
	installExtendedBuiltins(v, setGlobal)

	// globalThis (omitted when confined hosts disable it).
	if !cfg.OmitGlobalThis {
		globalID := v.NewObject()
		for a, val := range v.GlobalMap {
			v.Define(globalID, a, val)
		}
		setGlobal("globalThis", vm.ObjValue(globalID))
	}
}

func installMath(v *vm.Vm, setGlobal func(string, vm.Value)) {
	id := v.NewObject()
	v.Define(id, v.Atoms.Intern("PI"), vm.NumValue(math.Pi))
	v.Define(id, v.Atoms.Intern("E"), vm.NumValue(math.E))
	v.Define(id, v.Atoms.Intern("LN2"), vm.NumValue(math.Ln2))
	v.Define(id, v.Atoms.Intern("LN10"), vm.NumValue(math.Ln10))
	v.Define(id, v.Atoms.Intern("SQRT2"), vm.NumValue(math.Sqrt2))
	unary := func(name string, fn func(float64) float64) {
		v.Define(id, v.Atoms.Intern(name), v.NewNativeFunc(name, func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
			if len(args) == 0 {
				return vm.Ok(vm.NumValue(math.NaN()))
			}
			n, _ := vmInst.ToNumber(args[0])
			return vm.Ok(vm.NumValue(fn(n)))
		}))
	}
	unary("abs", math.Abs)
	unary("floor", math.Floor)
	unary("ceil", math.Ceil)
	unary("round", math.Round)
	unary("trunc", math.Trunc)
	unary("sqrt", math.Sqrt)
	unary("cbrt", math.Cbrt)
	unary("sin", math.Sin)
	unary("cos", math.Cos)
	unary("tan", math.Tan)
	unary("asin", math.Asin)
	unary("acos", math.Acos)
	unary("atan", math.Atan)
	unary("exp", math.Exp)
	unary("log", math.Log)
	unary("log2", math.Log2)
	unary("log10", math.Log10)
	unary("sign", func(x float64) float64 {
		switch {
		case math.IsNaN(x) || x == 0:
			return x
		case x > 0:
			return 1
		default:
			return -1
		}
	})
	v.Define(id, v.Atoms.Intern("pow"), v.NewNativeFunc("pow", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		if len(args) < 2 {
			return vm.Ok(vm.NumValue(math.NaN()))
		}
		a, _ := vmInst.ToNumber(args[0])
		b, _ := vmInst.ToNumber(args[1])
		return vm.Ok(vm.NumValue(math.Pow(a, b)))
	}))
	v.Define(id, v.Atoms.Intern("min"), v.NewNativeFunc("min", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		if len(args) == 0 {
			return vm.Ok(vm.NumValue(math.Inf(1)))
		}
		best, _ := vmInst.ToNumber(args[0])
		for _, a := range args[1:] {
			n, _ := vmInst.ToNumber(a)
			if math.IsNaN(n) || n < best {
				best = n
			}
		}
		return vm.Ok(vm.NumValue(best))
	}))
	v.Define(id, v.Atoms.Intern("max"), v.NewNativeFunc("max", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		if len(args) == 0 {
			return vm.Ok(vm.NumValue(math.Inf(-1)))
		}
		best, _ := vmInst.ToNumber(args[0])
		for _, a := range args[1:] {
			n, _ := vmInst.ToNumber(a)
			if math.IsNaN(n) || n > best {
				best = n
			}
		}
		return vm.Ok(vm.NumValue(best))
	}))
	setGlobal("Math", vm.ObjValue(id))
}

func installJSON(v *vm.Vm, setGlobal func(string, vm.Value)) {
	id := v.NewObject()
	v.Define(id, v.Atoms.Intern("stringify"), v.NewNativeFunc("stringify", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		if len(args) == 0 {
			return vm.Ok(vm.UndefValue())
		}
		if len(args) < 3 || args[2].Kind == vm.KindUndef || args[2].Kind == vm.KindNull {
			var sb strings.Builder
			writeJSONValue(vmInst, &sb, args[0], 0)
			return vm.Ok(vmInst.StrVal(sb.String()))
		}
		goVal := vmToGo(vmInst, args[0], 0)
		indent := ""
		if args[2].Kind == vm.KindNum {
			n := int(args[2].Num)
			if n > 10 {
				n = 10
			}
			if n > 0 {
				indent = strings.Repeat(" ", n)
			}
		} else {
			indent, _ = vmInst.ToString(args[2])
		}
		b, err := json.MarshalIndent(goVal, "", indent)
		if err != nil {
			return vm.ErrRes(vmInst.TypeError(err.Error()))
		}
		return vm.Ok(vmInst.StrVal(string(b)))
	}))
	v.Define(id, v.Atoms.Intern("parse"), v.NewNativeFunc("parse", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		// Reject a missing argument as empty JSON input.
		if len(args) == 0 {
			return vm.ErrRes(vmInst.SyntaxError("Unexpected end of JSON input"))
		}

		// Parse the text, throwing a RangeError for an over-long array and a SyntaxError otherwise.
		s, _ := vmInst.ToString(args[0])
		p := jsonParser{v: vmInst, s: s}
		val, err := p.parse()
		if err == errJSONArrayLength {
			return vm.ErrRes(vmInst.RangeError(err.Error()))
		}
		if err != nil {
			return vm.ErrRes(vmInst.SyntaxError(err.Error()))
		}
		return vm.Ok(val)
	}))
	setGlobal("JSON", vm.ObjValue(id))
}

func installObject(v *vm.Vm, setGlobal func(string, vm.Value)) {
	id := v.NewObject()
	v.Define(id, v.Atoms.Intern("keys"), v.NewNativeFunc("keys", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		if len(args) == 0 || args[0].Kind != vm.KindObj {
			return vm.Ok(vmInst.NewArray(nil))
		}
		obj := vmInst.Heap.Get(args[0].Obj)
		var out []vm.Value
		for i := range obj.Items {
			out = append(out, vmInst.StrVal(strconv.Itoa(i)))
		}
		for _, p := range obj.Props.List {
			if p.Flags&vm.PropDefault != 0 {
				out = append(out, vmInst.StrVal(vmInst.Atoms.Text(p.Key)))
			}
		}
		return vm.Ok(vmInst.NewArray(out))
	}))
	v.Define(id, v.Atoms.Intern("values"), v.NewNativeFunc("values", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		if len(args) == 0 || args[0].Kind != vm.KindObj {
			return vm.Ok(vmInst.NewArray(nil))
		}
		obj := vmInst.Heap.Get(args[0].Obj)
		var out []vm.Value
		out = append(out, obj.Items...)
		for _, p := range obj.Props.List {
			if p.Flags&vm.PropDefault != 0 {
				out = append(out, p.Value)
			}
		}
		return vm.Ok(vmInst.NewArray(out))
	}))
	v.Define(id, v.Atoms.Intern("entries"), v.NewNativeFunc("entries", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		if len(args) == 0 || args[0].Kind != vm.KindObj {
			return vm.Ok(vmInst.NewArray(nil))
		}
		obj := vmInst.Heap.Get(args[0].Obj)
		var out []vm.Value
		for i, el := range obj.Items {
			out = append(out, vmInst.NewArray([]vm.Value{vmInst.StrVal(strconv.Itoa(i)), el}))
		}
		for _, p := range obj.Props.List {
			if p.Flags&vm.PropDefault != 0 {
				out = append(out, vmInst.NewArray([]vm.Value{vmInst.StrVal(vmInst.Atoms.Text(p.Key)), p.Value}))
			}
		}
		return vm.Ok(vmInst.NewArray(out))
	}))
	v.Define(id, v.Atoms.Intern("assign"), v.NewNativeFunc("assign", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		if len(args) == 0 || args[0].Kind != vm.KindObj {
			return vm.ErrRes(vmInst.TypeError("Cannot convert undefined or null to object"))
		}
		dst := args[0].Obj
		for _, src := range args[1:] {
			if src.Kind != vm.KindObj {
				continue
			}
			for _, p := range vmInst.Heap.Get(src.Obj).Props.List {
				if p.Flags&vm.PropDefault != 0 {
					vmInst.Define(dst, p.Key, p.Value)
				}
			}
		}
		return vm.Ok(args[0])
	}))
	v.Define(id, v.Atoms.Intern("fromEntries"), v.NewNativeFunc("fromEntries", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		out := vmInst.NewObject()
		if len(args) > 0 && args[0].Kind == vm.KindObj {
			for _, entry := range vmInst.Heap.Get(args[0].Obj).Items {
				if entry.Kind == vm.KindObj {
					pair := vmInst.Heap.Get(entry.Obj).Items
					if len(pair) >= 2 {
						ks, _ := vmInst.ToString(pair[0])
						vmInst.Define(out, vmInst.Atoms.Intern(ks), pair[1])
					}
				}
			}
		}
		return vm.Ok(vm.ObjValue(out))
	}))
	v.Define(id, v.Atoms.Intern("create"), v.NewNativeFunc("create", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		proto := vm.NoID
		if len(args) > 0 && args[0].Kind == vm.KindObj {
			proto = args[0].Obj
		}
		return vm.Ok(vm.ObjValue(vmInst.Alloc(vm.NewObj(proto, vm.ObjOrdinary))))
	}))
	v.Define(id, v.Atoms.Intern("is"), v.NewNativeFunc("is", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		var a, b vm.Value
		if len(args) > 0 {
			a = args[0]
		}
		if len(args) > 1 {
			b = args[1]
		}
		return vm.Ok(vm.BoolValue(vmInst.SameValue(a, b)))
	}))
	setGlobal("Object", vm.ObjValue(id))
}

func installArray(v *vm.Vm, setGlobal func(string, vm.Value)) {
	proto := v.Realm.ArrayProto

	v.DefineHidden(proto, v.Atoms.Intern("push"), v.NewNativeFunc("push", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		if this.Kind != vm.KindObj {
			return vm.Ok(vm.NumValue(0))
		}
		obj := vmInst.Heap.Get(this.Obj)
		obj.Items = append(obj.Items, args...)
		return vm.Ok(vm.NumValue(float64(len(obj.Items))))
	}))
	v.DefineHidden(proto, v.Atoms.Intern("pop"), v.NewNativeFunc("pop", func(vmInst *vm.Vm, this vm.Value, _ []vm.Value) vm.Res {
		if this.Kind != vm.KindObj {
			return vm.Ok(vm.UndefValue())
		}
		obj := vmInst.Heap.Get(this.Obj)
		if len(obj.Items) == 0 {
			return vm.Ok(vm.UndefValue())
		}
		last := obj.Items[len(obj.Items)-1]
		obj.Items = obj.Items[:len(obj.Items)-1]
		return vm.Ok(last)
	}))
	v.DefineHidden(proto, v.Atoms.Intern("shift"), v.NewNativeFunc("shift", func(vmInst *vm.Vm, this vm.Value, _ []vm.Value) vm.Res {
		if this.Kind != vm.KindObj {
			return vm.Ok(vm.UndefValue())
		}
		obj := vmInst.Heap.Get(this.Obj)
		if len(obj.Items) == 0 {
			return vm.Ok(vm.UndefValue())
		}
		first := obj.Items[0]
		obj.Items = obj.Items[1:]
		return vm.Ok(first)
	}))
	v.DefineHidden(proto, v.Atoms.Intern("unshift"), v.NewNativeFunc("unshift", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		if this.Kind != vm.KindObj {
			return vm.Ok(vm.NumValue(0))
		}
		obj := vmInst.Heap.Get(this.Obj)
		obj.Items = append(append([]vm.Value(nil), args...), obj.Items...)
		return vm.Ok(vm.NumValue(float64(len(obj.Items))))
	}))
	v.DefineHidden(proto, v.Atoms.Intern("join"), v.NewNativeFunc("join", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		if this.Kind != vm.KindObj {
			return vm.Ok(vmInst.StrVal(""))
		}
		sep := ","
		if len(args) > 0 && args[0].Kind != vm.KindUndef {
			sep, _ = vmInst.ToString(args[0])
		}
		items := vmInst.Heap.Get(this.Obj).Items
		parts := make([]string, len(items))
		for i, el := range items {
			if el.Kind == vm.KindNull || el.Kind == vm.KindUndef {
				parts[i] = ""
			} else {
				parts[i], _ = vmInst.ToString(el)
			}
		}
		return vm.Ok(vmInst.StrVal(strings.Join(parts, sep)))
	}))
	v.DefineHidden(proto, v.Atoms.Intern("slice"), v.NewNativeFunc("slice", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		if this.Kind != vm.KindObj {
			return vm.Ok(vmInst.NewArray(nil))
		}
		items := vmInst.Heap.Get(this.Obj).Items
		n := len(items)
		start, end := 0, n
		if len(args) > 0 && args[0].Kind != vm.KindUndef {
			s, _ := vmInst.ToNumber(args[0])
			start = clampIdx(int(s), n)
		}
		if len(args) > 1 && args[1].Kind != vm.KindUndef {
			e, _ := vmInst.ToNumber(args[1])
			end = clampIdx(int(e), n)
		}
		if start > end {
			start = end
		}
		cp := make([]vm.Value, end-start)
		copy(cp, items[start:end])
		return vm.Ok(vmInst.NewArray(cp))
	}))
	v.DefineHidden(proto, v.Atoms.Intern("concat"), v.NewNativeFunc("concat", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		var out []vm.Value
		if this.Kind == vm.KindObj {
			out = append(out, vmInst.Heap.Get(this.Obj).Items...)
		}
		for _, a := range args {
			if a.Kind == vm.KindObj && vmInst.Heap.Get(a.Obj).Kind == vm.ObjArray {
				out = append(out, vmInst.Heap.Get(a.Obj).Items...)
			} else {
				out = append(out, a)
			}
		}
		return vm.Ok(vmInst.NewArray(out))
	}))
	v.DefineHidden(proto, v.Atoms.Intern("reverse"), v.NewNativeFunc("reverse", func(vmInst *vm.Vm, this vm.Value, _ []vm.Value) vm.Res {
		if this.Kind == vm.KindObj {
			items := vmInst.Heap.Get(this.Obj).Items
			for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
				items[i], items[j] = items[j], items[i]
			}
		}
		return vm.Ok(this)
	}))
	v.DefineHidden(proto, v.Atoms.Intern("includes"), v.NewNativeFunc("includes", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		if this.Kind != vm.KindObj || len(args) == 0 {
			return vm.Ok(vm.BoolValue(false))
		}
		for _, el := range vmInst.Heap.Get(this.Obj).Items {
			if vmInst.SameValueZero(el, args[0]) {
				return vm.Ok(vm.BoolValue(true))
			}
		}
		return vm.Ok(vm.BoolValue(false))
	}))
	v.DefineHidden(proto, v.Atoms.Intern("indexOf"), v.NewNativeFunc("indexOf", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		if this.Kind != vm.KindObj || len(args) == 0 {
			return vm.Ok(vm.NumValue(-1))
		}
		for i, el := range vmInst.Heap.Get(this.Obj).Items {
			if vmInst.StrictEq(el, args[0]) {
				return vm.Ok(vm.NumValue(float64(i)))
			}
		}
		return vm.Ok(vm.NumValue(-1))
	}))
	v.DefineHidden(proto, v.Atoms.Intern("at"), v.NewNativeFunc("at", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		if this.Kind != vm.KindObj {
			return vm.Ok(vm.UndefValue())
		}
		items := vmInst.Heap.Get(this.Obj).Items
		idx := 0
		if len(args) > 0 {
			n, _ := vmInst.ToNumber(args[0])
			idx = int(n)
		}
		if idx < 0 {
			idx += len(items)
		}
		if idx < 0 || idx >= len(items) {
			return vm.Ok(vm.UndefValue())
		}
		return vm.Ok(items[idx])
	}))
	v.DefineHidden(proto, v.Atoms.Intern("map"), v.NewNativeFunc("map", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		if this.Kind != vm.KindObj || len(args) == 0 {
			return vm.Ok(vmInst.NewArray(nil))
		}
		items := vmInst.Heap.Get(this.Obj).Items
		out := make([]vm.Value, len(items))
		var cbArgs [3]vm.Value
		cbArgs[2] = this
		cb := vmInst.PrepareCallback(args[0])
		for i, el := range items {
			cbArgs[0] = el
			cbArgs[1] = vm.NumValue(float64(i))
			res := cb.CallFast(vm.UndefValue(), cbArgs[:])
			if res.IsErr {
				return res
			}
			out[i] = res.Value
		}
		return vm.Ok(vmInst.NewArray(out))
	}))
	v.DefineHidden(proto, v.Atoms.Intern("filter"), v.NewNativeFunc("filter", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		if this.Kind != vm.KindObj || len(args) == 0 {
			return vm.Ok(vmInst.NewArray(nil))
		}
		items := vmInst.Heap.Get(this.Obj).Items
		out := make([]vm.Value, 0, len(items)/2)
		var cbArgs [3]vm.Value
		cbArgs[2] = this
		cb := vmInst.PrepareCallback(args[0])
		for i, el := range items {
			cbArgs[0] = el
			cbArgs[1] = vm.NumValue(float64(i))
			res := cb.CallFast(vm.UndefValue(), cbArgs[:])
			if res.IsErr {
				return res
			}
			if vmInst.Truthy(res.Value) {
				out = append(out, el)
			}
		}
		return vm.Ok(vmInst.NewArray(out))
	}))
	v.DefineHidden(proto, v.Atoms.Intern("reduce"), v.NewNativeFunc("reduce", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		if this.Kind != vm.KindObj || len(args) == 0 {
			return vm.ErrRes(vmInst.TypeError("Reduce of empty array with no initial value"))
		}
		items := vmInst.Heap.Get(this.Obj).Items
		var acc vm.Value
		start := 0
		if len(args) >= 2 {
			acc = args[1]
		} else {
			if len(items) == 0 {
				return vm.ErrRes(vmInst.TypeError("Reduce of empty array with no initial value"))
			}
			acc = items[0]
			start = 1
		}
		var cbArgs [4]vm.Value
		cbArgs[3] = this
		cb := vmInst.PrepareCallback(args[0])
		for i := start; i < len(items); i++ {
			cbArgs[0] = acc
			cbArgs[1] = items[i]
			cbArgs[2] = vm.NumValue(float64(i))
			res := cb.CallFast(vm.UndefValue(), cbArgs[:])
			if res.IsErr {
				return res
			}
			acc = res.Value
		}
		return vm.Ok(acc)
	}))
	v.DefineHidden(proto, v.Atoms.Intern("forEach"), v.NewNativeFunc("forEach", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		if this.Kind != vm.KindObj || len(args) == 0 {
			return vm.Ok(vm.UndefValue())
		}
		items := append([]vm.Value(nil), vmInst.Heap.Get(this.Obj).Items...)
		for i, el := range items {
			res := vmInst.Call(args[0], vm.UndefValue(), []vm.Value{el, vm.NumValue(float64(i)), this})
			if res.IsErr {
				return res
			}
		}
		return vm.Ok(vm.UndefValue())
	}))
	v.DefineHidden(proto, v.Atoms.Intern("find"), v.NewNativeFunc("find", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		if this.Kind != vm.KindObj || len(args) == 0 {
			return vm.Ok(vm.UndefValue())
		}
		items := append([]vm.Value(nil), vmInst.Heap.Get(this.Obj).Items...)
		for i, el := range items {
			res := vmInst.Call(args[0], vm.UndefValue(), []vm.Value{el, vm.NumValue(float64(i)), this})
			if res.IsErr {
				return res
			}
			if vmInst.Truthy(res.Value) {
				return vm.Ok(el)
			}
		}
		return vm.Ok(vm.UndefValue())
	}))
	v.DefineHidden(proto, v.Atoms.Intern("findIndex"), v.NewNativeFunc("findIndex", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		if this.Kind != vm.KindObj || len(args) == 0 {
			return vm.Ok(vm.NumValue(-1))
		}
		items := append([]vm.Value(nil), vmInst.Heap.Get(this.Obj).Items...)
		for i, el := range items {
			res := vmInst.Call(args[0], vm.UndefValue(), []vm.Value{el, vm.NumValue(float64(i)), this})
			if res.IsErr {
				return res
			}
			if vmInst.Truthy(res.Value) {
				return vm.Ok(vm.NumValue(float64(i)))
			}
		}
		return vm.Ok(vm.NumValue(-1))
	}))
	v.DefineHidden(proto, v.Atoms.Intern("splice"), v.NewNativeFunc("splice", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		if this.Kind != vm.KindObj {
			return vm.Ok(vmInst.NewArray(nil))
		}
		obj := vmInst.Heap.Get(this.Obj)
		n := len(obj.Items)
		if len(args) == 0 {
			return vm.Ok(vmInst.NewArray(nil))
		}
		startF, _ := vmInst.ToNumber(args[0])
		start := clampIdx(int(startF), n)
		delCount := n - start
		if len(args) > 1 && args[1].Kind != vm.KindUndef {
			dF, _ := vmInst.ToNumber(args[1])
			delCount = int(dF)
			if delCount < 0 {
				delCount = 0
			}
			if delCount > n-start {
				delCount = n - start
			}
		}
		removed := make([]vm.Value, delCount)
		copy(removed, obj.Items[start:start+delCount])
		var insert []vm.Value
		if len(args) > 2 {
			insert = args[2:]
		}
		next := make([]vm.Value, 0, n-delCount+len(insert))
		next = append(next, obj.Items[:start]...)
		next = append(next, insert...)
		next = append(next, obj.Items[start+delCount:]...)
		obj.Items = next
		return vm.Ok(vmInst.NewArray(removed))
	}))
	v.DefineHidden(proto, v.Atoms.Intern("some"), v.NewNativeFunc("some", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		if this.Kind != vm.KindObj || len(args) == 0 {
			return vm.Ok(vm.BoolValue(false))
		}
		items := append([]vm.Value(nil), vmInst.Heap.Get(this.Obj).Items...)
		for i, el := range items {
			res := vmInst.Call(args[0], vm.UndefValue(), []vm.Value{el, vm.NumValue(float64(i)), this})
			if res.IsErr {
				return res
			}
			if vmInst.Truthy(res.Value) {
				return vm.Ok(vm.BoolValue(true))
			}
		}
		return vm.Ok(vm.BoolValue(false))
	}))
	v.DefineHidden(proto, v.Atoms.Intern("every"), v.NewNativeFunc("every", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		if this.Kind != vm.KindObj || len(args) == 0 {
			return vm.Ok(vm.BoolValue(true))
		}
		items := append([]vm.Value(nil), vmInst.Heap.Get(this.Obj).Items...)
		for i, el := range items {
			res := vmInst.Call(args[0], vm.UndefValue(), []vm.Value{el, vm.NumValue(float64(i)), this})
			if res.IsErr {
				return res
			}
			if !vmInst.Truthy(res.Value) {
				return vm.Ok(vm.BoolValue(false))
			}
		}
		return vm.Ok(vm.BoolValue(true))
	}))
	v.DefineHidden(proto, v.Atoms.Intern("sort"), v.NewNativeFunc("sort", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		if this.Kind != vm.KindObj {
			return vm.Ok(this)
		}
		items := vmInst.Heap.Get(this.Obj).Items
		if len(items) < 2 {
			return vm.Ok(this)
		}
		if len(args) > 0 && args[0].Kind != vm.KindUndef {
			cb := vmInst.PrepareCallback(args[0])
			tmp := make([]vm.Value, len(items))
			stableMergeSort(items, tmp, vmInst, &cb)
			return vm.Ok(this)
		}
		slices.SortStableFunc(items, func(a, b vm.Value) int {
			sa, _ := vmInst.ToString(a)
			sb, _ := vmInst.ToString(b)
			if sa < sb {
				return -1
			}
			if sa > sb {
				return 1
			}
			return 0
		})
		return vm.Ok(this)
	}))
	v.DefineHidden(proto, v.Atoms.Intern("flat"), v.NewNativeFunc("flat", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		if this.Kind != vm.KindObj {
			return vm.Ok(vmInst.NewArray(nil))
		}
		depth := 1
		if len(args) > 0 && args[0].Kind != vm.KindUndef {
			n, _ := vmInst.ToNumber(args[0])
			depth = int(n)
		}
		var flatten func(items []vm.Value, d int) []vm.Value
		flatten = func(items []vm.Value, d int) []vm.Value {
			var out []vm.Value
			for _, el := range items {
				if d > 0 && el.Kind == vm.KindObj && vmInst.Heap.Get(el.Obj).Kind == vm.ObjArray {
					out = append(out, flatten(vmInst.Heap.Get(el.Obj).Items, d-1)...)
				} else {
					out = append(out, el)
				}
			}
			return out
		}
		return vm.Ok(vmInst.NewArray(flatten(vmInst.Heap.Get(this.Obj).Items, depth)))
	}))

	// Array constructor
	arrCtor := v.NewNativeFunc("Array", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		if len(args) == 1 && args[0].Kind == vm.KindNum {
			// Reject a fractional, negative, NaN, or over-cap length before allocating its items.
			num := args[0].Num
			if !(num >= 0 && num <= vm.MaxArrayItems) || num != math.Trunc(num) {
				return vm.ErrRes(vmInst.RangeError("Invalid array length"))
			}

			// Fill the new array with undefined holes.
			items := make([]vm.Value, int(num))
			for i := range items {
				items[i] = vm.UndefValue()
			}
			return vm.Ok(vmInst.NewArray(items))
		}
		return vm.Ok(vmInst.NewArray(append([]vm.Value(nil), args...)))
	})
	v.Heap.Get(arrCtor.Obj).Flags |= vm.FlagConstructor
	v.Define(arrCtor.Obj, v.Atoms.Intern("isArray"), v.NewNativeFunc("isArray", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		if len(args) > 0 && args[0].Kind == vm.KindObj && vmInst.Heap.Get(args[0].Obj).Kind == vm.ObjArray {
			return vm.Ok(vm.BoolValue(true))
		}
		return vm.Ok(vm.BoolValue(false))
	}))
	v.Define(arrCtor.Obj, v.Atoms.Intern("from"), v.NewNativeFunc("from", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		if len(args) == 0 {
			return vm.Ok(vmInst.NewArray(nil))
		}
		var mapFn vm.Value
		hasMap := len(args) > 1 && args[1].Kind != vm.KindUndef
		if hasMap {
			mapFn = args[1]
		}
		var items []vm.Value
		if args[0].Kind == vm.KindObj {
			obj := vmInst.Heap.Get(args[0].Obj)
			switch {
			case obj.Kind == vm.ObjArray:
				items = append([]vm.Value(nil), obj.Items...)
			case obj.Kind == vm.ObjSet && obj.Table != nil:
				items = make([]vm.Value, 0, obj.Table.Live)
				for _, e := range obj.Table.Entries {
					if !e.Deleted {
						items = append(items, e.Key)
					}
				}
			case obj.Kind == vm.ObjMap && obj.Table != nil:
				items = make([]vm.Value, 0, obj.Table.Live)
				for _, e := range obj.Table.Entries {
					if !e.Deleted {
						items = append(items, vmInst.NewArray([]vm.Value{e.Key, e.Val}))
					}
				}
			case obj.Kind == vm.ObjMapIter && obj.MapIter != nil && obj.MapIter.Target != vm.NoID:
				target := vmInst.Heap.Get(obj.MapIter.Target)
				if target.Table != nil {
					for i := obj.MapIter.Pos; i < len(target.Table.Entries); i++ {
						e := target.Table.Entries[i]
						if e.Deleted {
							continue
						}
						switch obj.MapIter.Kind {
						case vm.IterKeys:
							items = append(items, e.Key)
						case vm.IterValues:
							if target.Kind == vm.ObjSet {
								items = append(items, e.Key)
							} else {
								items = append(items, e.Val)
							}
						default:
							if target.Kind == vm.ObjSet {
								items = append(items, vmInst.NewArray([]vm.Value{e.Key, e.Key}))
							} else {
								items = append(items, vmInst.NewArray([]vm.Value{e.Key, e.Val}))
							}
						}
					}
					obj.MapIter.Pos = len(target.Table.Entries)
				}
			case obj.Kind == vm.ObjBytes && obj.Bytes != nil && obj.Bytes.Store != vm.NoID:
				buf := vmInst.Heap.Get(obj.Bytes.Store).Storage
				end := obj.Bytes.Start + obj.Bytes.Len
				if end > len(buf) {
					end = len(buf)
				}
				if obj.Bytes.Start >= 0 && obj.Bytes.Start <= end {
					items = make([]vm.Value, end-obj.Bytes.Start)
					for i, b := range buf[obj.Bytes.Start:end] {
						items[i] = vm.NumValue(float64(b))
					}
				}
			default:
				if lp, ok := obj.Props.Get(vmInst.Names.Length); ok {
					n := int(lp.Value.Num)
					if n > 0 {
						items = make([]vm.Value, n)
						for i := 0; i < n; i++ {
							items[i] = vm.UndefValue()
						}
					}
				}
			}
		} else if args[0].Kind == vm.KindStr {
			for _, r := range vmInst.Text(args[0].Str) {
				items = append(items, vmInst.StrVal(string(r)))
			}
		}
		if hasMap {
			cb := vmInst.PrepareCallback(mapFn)
			var cbArgs [2]vm.Value
			for i, el := range items {
				cbArgs[0] = el
				cbArgs[1] = vm.NumValue(float64(i))
				res := cb.CallFast(vm.UndefValue(), cbArgs[:])
				if res.IsErr {
					return res
				}
				items[i] = res.Value
			}
		}
		return vm.Ok(vmInst.NewArray(items))
	}))
	v.Define(arrCtor.Obj, v.Atoms.Intern("of"), v.NewNativeFunc("of", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		return vm.Ok(vmInst.NewArray(append([]vm.Value(nil), args...)))
	}))
	v.DefineHidden(arrCtor.Obj, v.Names.Prototype, vm.ObjValue(proto))
	setGlobal("Array", arrCtor)
}

func installString(v *vm.Vm, setGlobal func(string, vm.Value)) {
	proto := v.Realm.StringProto
	v.DefineHidden(proto, v.Atoms.Intern("toUpperCase"), v.NewNativeFunc("toUpperCase", func(vmInst *vm.Vm, this vm.Value, _ []vm.Value) vm.Res {
		s, _ := vmInst.ToString(this)
		return vm.Ok(vmInst.StrVal(strings.ToUpper(s)))
	}))
	v.DefineHidden(proto, v.Atoms.Intern("toLowerCase"), v.NewNativeFunc("toLowerCase", func(vmInst *vm.Vm, this vm.Value, _ []vm.Value) vm.Res {
		s, _ := vmInst.ToString(this)
		return vm.Ok(vmInst.StrVal(strings.ToLower(s)))
	}))
	v.DefineHidden(proto, v.Atoms.Intern("trim"), v.NewNativeFunc("trim", func(vmInst *vm.Vm, this vm.Value, _ []vm.Value) vm.Res {
		s, _ := vmInst.ToString(this)
		return vm.Ok(vmInst.StrVal(strings.TrimSpace(s)))
	}))
	v.DefineHidden(proto, v.Atoms.Intern("split"), v.NewNativeFunc("split", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		s, _ := vmInst.ToString(this)
		if len(args) == 0 || args[0].Kind == vm.KindUndef {
			return vm.Ok(vmInst.NewArray([]vm.Value{vmInst.StrVal(s)}))
		}
		sep, _ := vmInst.ToString(args[0])
		parts := strings.Split(s, sep)
		out := make([]vm.Value, len(parts))
		for i, p := range parts {
			out[i] = vmInst.StrVal(p)
		}
		return vm.Ok(vmInst.NewArray(out))
	}))
	v.DefineHidden(proto, v.Atoms.Intern("slice"), v.NewNativeFunc("slice", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		s, _ := vmInst.ToString(this)
		runes := []rune(s)
		n := len(runes)
		start, end := 0, n
		if len(args) > 0 && args[0].Kind != vm.KindUndef {
			v0, _ := vmInst.ToNumber(args[0])
			start = clampIdx(int(v0), n)
		}
		if len(args) > 1 && args[1].Kind != vm.KindUndef {
			v1, _ := vmInst.ToNumber(args[1])
			end = clampIdx(int(v1), n)
		}
		if start > end {
			start = end
		}
		return vm.Ok(vmInst.StrVal(string(runes[start:end])))
	}))
	v.DefineHidden(proto, v.Atoms.Intern("includes"), v.NewNativeFunc("includes", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		s, _ := vmInst.ToString(this)
		if len(args) == 0 {
			return vm.Ok(vm.BoolValue(false))
		}
		sub, _ := vmInst.ToString(args[0])
		return vm.Ok(vm.BoolValue(strings.Contains(s, sub)))
	}))
	v.DefineHidden(proto, v.Atoms.Intern("startsWith"), v.NewNativeFunc("startsWith", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		s, _ := vmInst.ToString(this)
		if len(args) == 0 {
			return vm.Ok(vm.BoolValue(false))
		}
		sub, _ := vmInst.ToString(args[0])
		return vm.Ok(vm.BoolValue(strings.HasPrefix(s, sub)))
	}))
	v.DefineHidden(proto, v.Atoms.Intern("endsWith"), v.NewNativeFunc("endsWith", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		s, _ := vmInst.ToString(this)
		if len(args) == 0 {
			return vm.Ok(vm.BoolValue(false))
		}
		sub, _ := vmInst.ToString(args[0])
		return vm.Ok(vm.BoolValue(strings.HasSuffix(s, sub)))
	}))
	v.DefineHidden(proto, v.Atoms.Intern("indexOf"), v.NewNativeFunc("indexOf", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		s, _ := vmInst.ToString(this)
		if len(args) == 0 {
			return vm.Ok(vm.NumValue(-1))
		}
		sub, _ := vmInst.ToString(args[0])
		return vm.Ok(vm.NumValue(float64(strings.Index(s, sub))))
	}))
	v.DefineHidden(proto, v.Atoms.Intern("replace"), v.NewNativeFunc("replace", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		s, _ := vmInst.ToString(this)
		if len(args) < 2 {
			return vm.Ok(vmInst.StrVal(s))
		}
		old, _ := vmInst.ToString(args[0])
		rep, _ := vmInst.ToString(args[1])
		return vm.Ok(vmInst.StrVal(strings.Replace(s, old, rep, 1)))
	}))
	v.DefineHidden(proto, v.Atoms.Intern("replaceAll"), v.NewNativeFunc("replaceAll", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		s, _ := vmInst.ToString(this)
		if len(args) < 2 {
			return vm.Ok(vmInst.StrVal(s))
		}
		old, _ := vmInst.ToString(args[0])
		rep, _ := vmInst.ToString(args[1])
		return vm.Ok(vmInst.StrVal(strings.ReplaceAll(s, old, rep)))
	}))
	v.DefineHidden(proto, v.Atoms.Intern("repeat"), v.NewNativeFunc("repeat", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		s, _ := vmInst.ToString(this)
		n := 0
		if len(args) > 0 {
			f, _ := vmInst.ToNumber(args[0])
			n = int(f)
		}
		if n < 0 {
			return vm.ErrRes(vmInst.RangeError("Invalid count value"))
		}
		return vm.Ok(vmInst.StrVal(strings.Repeat(s, n)))
	}))
	strCtor := v.NewNativeFunc("String", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		if len(args) == 0 {
			return vm.Ok(vmInst.StrVal(""))
		}
		s, _ := vmInst.ToString(args[0])
		return vm.Ok(vmInst.StrVal(s))
	})
	var asciiChars [128]vm.Value
	for i := 0; i < 128; i++ {
		asciiChars[i] = v.StrVal(string(byte(i)))
	}
	v.Define(strCtor.Obj, v.Atoms.Intern("fromCharCode"), v.NewNativeFunc("fromCharCode", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		if len(args) == 1 {
			n, _ := vmInst.ToNumber(args[0])
			code := uint16(int(n))
			if code < 128 {
				return vm.Ok(asciiChars[code])
			}
			return vm.Ok(vmInst.StrVal(string(rune(code))))
		}
		runes := make([]rune, len(args))
		for i, a := range args {
			n, _ := vmInst.ToNumber(a)
			runes[i] = rune(uint16(int(n)))
		}
		return vm.Ok(vmInst.StrVal(string(runes)))
	}))
	v.DefineHidden(strCtor.Obj, v.Names.Prototype, vm.ObjValue(proto))
	setGlobal("String", strCtor)
}

func installNumber(v *vm.Vm, setGlobal func(string, vm.Value)) {
	numCtor := v.NewNativeFunc("Number", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		if len(args) == 0 {
			return vm.Ok(vm.NumValue(0))
		}
		n, _ := vmInst.ToNumber(args[0])
		return vm.Ok(vm.NumValue(n))
	})
	v.Define(numCtor.Obj, v.Atoms.Intern("isNaN"), v.NewNativeFunc("isNaN", func(_ *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		return vm.Ok(vm.BoolValue(len(args) > 0 && args[0].Kind == vm.KindNum && math.IsNaN(args[0].Num)))
	}))
	v.Define(numCtor.Obj, v.Atoms.Intern("isFinite"), v.NewNativeFunc("isFinite", func(_ *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		return vm.Ok(vm.BoolValue(len(args) > 0 && args[0].Kind == vm.KindNum && !math.IsNaN(args[0].Num) && !math.IsInf(args[0].Num, 0)))
	}))
	v.Define(numCtor.Obj, v.Atoms.Intern("isInteger"), v.NewNativeFunc("isInteger", func(_ *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		if len(args) == 0 || args[0].Kind != vm.KindNum {
			return vm.Ok(vm.BoolValue(false))
		}
		f := args[0].Num
		return vm.Ok(vm.BoolValue(!math.IsNaN(f) && !math.IsInf(f, 0) && math.Trunc(f) == f))
	}))
	v.Define(numCtor.Obj, v.Atoms.Intern("MAX_SAFE_INTEGER"), vm.NumValue(9007199254740991))
	v.Define(numCtor.Obj, v.Atoms.Intern("MIN_SAFE_INTEGER"), vm.NumValue(-9007199254740991))
	setGlobal("Number", numCtor)

	boolCtor := v.NewNativeFunc("Boolean", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		if len(args) == 0 {
			return vm.Ok(vm.BoolValue(false))
		}
		return vm.Ok(vm.BoolValue(vmInst.Truthy(args[0])))
	})
	setGlobal("Boolean", boolCtor)
}

func installErrors(v *vm.Vm, setGlobal func(string, vm.Value)) {
	mkErr := func(name string, proto vm.Id) {
		fn := v.NewNativeFunc(name, func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
			msg := ""
			if len(args) > 0 && args[0].Kind != vm.KindUndef {
				msg, _ = vmInst.ToString(args[0])
			}
			val := vmInst.Failure(proto, msg, vm.DiagnosticExecutionFailure)
			if val.Kind == vm.KindObj {
				vmInst.DefineHidden(val.Obj, vmInst.Names.Name, vmInst.StrVal(name))
				vmInst.DefineHidden(val.Obj, vmInst.Names.Message, vmInst.StrVal(msg))
				stack := name
				if msg != "" {
					stack = name + ": " + msg
				}
				vmInst.DefineHidden(val.Obj, vmInst.Atoms.Intern("stack"), vmInst.StrVal(stack))
			}
			return vm.Ok(val)
		})
		v.Heap.Get(fn.Obj).Flags |= vm.FlagConstructor
		v.DefineHidden(fn.Obj, v.Names.Prototype, vm.ObjValue(proto))
		setGlobal(name, fn)
	}
	mkErr("Error", v.Realm.ErrorProto)
	mkErr("TypeError", v.Realm.TypeErrorProto)
	mkErr("RangeError", v.Realm.RangeErrorProto)
	mkErr("SyntaxError", v.Realm.SyntaxErrorProto)
	mkErr("ReferenceError", v.Realm.ReferenceErrorProto)
}

func stableMergeSort(items, tmp []vm.Value, vmInst *vm.Vm, cb *vm.CallbackRunner) {
	n := len(items)
	if n <= 1 {
		return
	}
	if n <= 16 {
		for i := 1; i < n; i++ {
			key := items[i]
			j := i - 1
			for j >= 0 {
				r := cb.CallFast2(items[j], key)
				if r.IsErr {
					return
				}
				var cmp float64
				if r.Value.Kind == vm.KindNum {
					cmp = r.Value.Num
				} else {
					cmp, _ = vmInst.ToNumber(r.Value)
				}
				if cmp <= 0 {
					break
				}
				items[j+1] = items[j]
				j--
			}
			items[j+1] = key
		}
		return
	}
	mid := n / 2
	stableMergeSort(items[:mid], tmp[:mid], vmInst, cb)
	stableMergeSort(items[mid:], tmp[mid:], vmInst, cb)
	// Fast check: if already ordered, skip merge.
	r := cb.CallFast2(items[mid-1], items[mid])
	if !r.IsErr {
		var cmp float64
		if r.Value.Kind == vm.KindNum {
			cmp = r.Value.Num
		} else {
			cmp, _ = vmInst.ToNumber(r.Value)
		}
		if cmp <= 0 {
			return
		}
	}
	copy(tmp[:n], items)
	i, j, k := 0, mid, 0
	for i < mid && j < n {
		r := cb.CallFast2(tmp[i], tmp[j])
		if r.IsErr {
			copy(items[k:], tmp[i:mid])
			return
		}
		var cmp float64
		if r.Value.Kind == vm.KindNum {
			cmp = r.Value.Num
		} else {
			cmp, _ = vmInst.ToNumber(r.Value)
		}
		if cmp <= 0 {
			items[k] = tmp[i]
			i++
		} else {
			items[k] = tmp[j]
			j++
		}
		k++
	}
	if i < mid {
		copy(items[k:], tmp[i:mid])
	} else if j < n {
		copy(items[k:], tmp[j:n])
	}
}

func clampIdx(i, n int) int {
	if i < 0 {
		i += n
		if i < 0 {
			return 0
		}
	}
	if i > n {
		return n
	}
	return i
}

// FormatValue renders a VM value in a concise, human-friendly REPL format.
func FormatValue(v *vm.Vm, val vm.Value) string {
	return formatValueDepth(v, val, 0)
}

func formatValueDepth(v *vm.Vm, val vm.Value, depth int) string {
	if depth > 6 {
		return "[...]"
	}
	switch val.Kind {
	case vm.KindUndef, vm.KindUninit:
		return "undefined"
	case vm.KindNull:
		return "null"
	case vm.KindBool:
		if val.Bool {
			return "true"
		}
		return "false"
	case vm.KindNum:
		if math.IsNaN(val.Num) {
			return "NaN"
		}
		if math.IsInf(val.Num, 1) {
			return "Infinity"
		}
		if math.IsInf(val.Num, -1) {
			return "-Infinity"
		}
		return strconv.FormatFloat(val.Num, 'g', -1, 64)
	case vm.KindStr:
		return strconv.Quote(v.Text(val.Str))
	case vm.KindBigInt:
		if val.Obj != vm.NoID && v.Heap.Get(val.Obj).BigInt != nil {
			return v.Heap.Get(val.Obj).BigInt.String() + "n"
		}
		return "0n"
	case vm.KindObj:
		obj := v.Heap.Get(val.Obj)
		switch obj.Kind {
		case vm.ObjClosure:
			if obj.Closure != nil && obj.Closure.Proto != nil {
				name := v.Atoms.Text(obj.Closure.Proto.Name)
				if name != "" {
					return fmt.Sprintf("[Function: %s]", name)
				}
			}
			return "[Function (anonymous)]"
		case vm.ObjNative:
			if obj.Native != nil && obj.Native.Name != "" {
				return fmt.Sprintf("[Function: %s]", obj.Native.Name)
			}
			return "[Function (native)]"
		case vm.ObjArray:
			parts := make([]string, len(obj.Items))
			for i, el := range obj.Items {
				parts[i] = formatValueDepth(v, el, depth+1)
			}
			return "[ " + strings.Join(parts, ", ") + " ]"
		default:
			if obj.Failure != nil {
				return obj.Failure.Message
			}
			var parts []string
			for _, p := range obj.Props.List {
				if p.Flags&vm.PropDefault != 0 {
					parts = append(parts, fmt.Sprintf("%s: %s", v.Atoms.Text(p.Key), formatValueDepth(v, p.Value, depth+1)))
				}
			}
			if len(parts) == 0 {
				return "{}"
			}
			return "{ " + strings.Join(parts, ", ") + " }"
		}
	default:
		return "undefined"
	}
}

func writeJSONString(sb *strings.Builder, s string) {
	sb.WriteByte('"')
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x20 && c != '"' && c != '\\' {
			continue
		}
		if i > start {
			sb.WriteString(s[start:i])
		}
		switch c {
		case '"':
			sb.WriteString(`\"`)
		case '\\':
			sb.WriteString(`\\`)
		case '\b':
			sb.WriteString(`\b`)
		case '\f':
			sb.WriteString(`\f`)
		case '\n':
			sb.WriteString(`\n`)
		case '\r':
			sb.WriteString(`\r`)
		case '\t':
			sb.WriteString(`\t`)
		default:
			fmt.Fprintf(sb, `\u%04x`, c)
		}
		start = i + 1
	}
	if start < len(s) {
		sb.WriteString(s[start:])
	}
	sb.WriteByte('"')
}

func writeJSONValue(v *vm.Vm, sb *strings.Builder, val vm.Value, depth int) {
	if depth > 32 {
		sb.WriteString("null")
		return
	}
	switch val.Kind {
	case vm.KindNull, vm.KindUndef, vm.KindUninit:
		sb.WriteString("null")
	case vm.KindBool:
		if val.Bool {
			sb.WriteString("true")
		} else {
			sb.WriteString("false")
		}
	case vm.KindNum:
		if math.IsNaN(val.Num) || math.IsInf(val.Num, 0) {
			sb.WriteString("null")
			return
		}
		var buf [32]byte
		if val.Num == float64(int64(val.Num)) && val.Num >= -1e15 && val.Num <= 1e15 {
			sb.Write(strconv.AppendInt(buf[:0], int64(val.Num), 10))
		} else {
			sb.Write(strconv.AppendFloat(buf[:0], val.Num, 'g', -1, 64))
		}
	case vm.KindStr:
		writeJSONString(sb, v.Text(val.Str))
	case vm.KindObj:
		obj := v.Heap.Get(val.Obj)
		if obj.Kind == vm.ObjArray {
			sb.WriteByte('[')
			for i, el := range obj.Items {
				if i > 0 {
					sb.WriteByte(',')
				}
				writeJSONValue(v, sb, el, depth+1)
			}
			sb.WriteByte(']')
			return
		}
		sb.WriteByte('{')
		first := true
		for _, p := range obj.Props.List {
			if p.Flags&vm.PropDefault == 0 {
				continue
			}
			if p.Value.Kind == vm.KindUndef || p.Value.Kind == vm.KindUninit {
				continue
			}
			if !first {
				sb.WriteByte(',')
			}
			first = false
			writeJSONString(sb, v.Atoms.Text(p.Key))
			sb.WriteByte(':')
			writeJSONValue(v, sb, p.Value, depth+1)
		}
		sb.WriteByte('}')
	default:
		sb.WriteString("null")
	}
}

// errJSONArrayLength is the JSON.parse failure for an array longer than vm.MaxArrayItems, thrown as a RangeError
// like the other array-creating built-ins rather than as a SyntaxError.
var errJSONArrayLength = errors.New("Invalid array length")

type jsonParser struct {
	v   *vm.Vm
	s   string
	pos int
}

func (p *jsonParser) skipWS() {
	for p.pos < len(p.s) {
		switch p.s[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		default:
			return
		}
	}
}

func (p *jsonParser) parse() (vm.Value, error) {
	p.skipWS()
	val, err := p.parseValue(0)
	if err != nil {
		return vm.UndefValue(), err
	}
	p.skipWS()
	if p.pos != len(p.s) {
		return vm.UndefValue(), fmt.Errorf("unexpected trailing character at %d", p.pos)
	}
	return val, nil
}

func (p *jsonParser) parseValue(depth int) (vm.Value, error) {
	if depth > 64 {
		return vm.UndefValue(), fmt.Errorf("JSON nesting too deep")
	}
	p.skipWS()
	if p.pos >= len(p.s) {
		return vm.UndefValue(), fmt.Errorf("unexpected end of JSON input")
	}
	switch p.s[p.pos] {
	case '{':
		return p.parseObject(depth + 1)
	case '[':
		return p.parseArray(depth + 1)
	case '"':
		str, err := p.parseString()
		if err != nil {
			return vm.UndefValue(), err
		}
		return p.v.StrVal(str), nil
	case 't':
		if strings.HasPrefix(p.s[p.pos:], "true") {
			p.pos += 4
			return vm.BoolValue(true), nil
		}
		return vm.UndefValue(), fmt.Errorf("invalid token at %d", p.pos)
	case 'f':
		if strings.HasPrefix(p.s[p.pos:], "false") {
			p.pos += 5
			return vm.BoolValue(false), nil
		}
		return vm.UndefValue(), fmt.Errorf("invalid token at %d", p.pos)
	case 'n':
		if strings.HasPrefix(p.s[p.pos:], "null") {
			p.pos += 4
			return vm.NullValue(), nil
		}
		return vm.UndefValue(), fmt.Errorf("invalid token at %d", p.pos)
	default:
		return p.parseNumber()
	}
}

func (p *jsonParser) parseObject(depth int) (vm.Value, error) {
	p.pos++ // skip '{'
	id := p.v.NewObject()
	p.skipWS()
	if p.pos < len(p.s) && p.s[p.pos] == '}' {
		p.pos++
		return vm.ObjValue(id), nil
	}
	for {
		p.skipWS()
		if p.pos >= len(p.s) || p.s[p.pos] != '"' {
			return vm.UndefValue(), fmt.Errorf("expected string key at %d", p.pos)
		}
		key, err := p.parseString()
		if err != nil {
			return vm.UndefValue(), err
		}
		p.skipWS()
		if p.pos >= len(p.s) || p.s[p.pos] != ':' {
			return vm.UndefValue(), fmt.Errorf("expected ':' at %d", p.pos)
		}
		p.pos++
		val, err := p.parseValue(depth)
		if err != nil {
			return vm.UndefValue(), err
		}
		p.v.Define(id, p.v.Atoms.Intern(key), val)
		p.skipWS()
		if p.pos >= len(p.s) {
			return vm.UndefValue(), fmt.Errorf("unterminated object")
		}
		if p.s[p.pos] == '}' {
			p.pos++
			return vm.ObjValue(id), nil
		}
		if p.s[p.pos] != ',' {
			return vm.UndefValue(), fmt.Errorf("expected ',' or '}' at %d", p.pos)
		}
		p.pos++
	}
}

// parseArray parses a JSON array at p.pos, failing with errJSONArrayLength once it would pass vm.MaxArrayItems.
func (p *jsonParser) parseArray(depth int) (vm.Value, error) {
	// Consume '[' and return early for an empty array.
	p.pos++
	p.skipWS()
	if p.pos < len(p.s) && p.s[p.pos] == ']' {
		p.pos++
		return p.v.NewArray(nil), nil
	}

	// Parse elements until ']', checking the length cap after each element so a malformed tail stays a SyntaxError.
	items := make([]vm.Value, 0, 8)
	for {
		val, err := p.parseValue(depth)
		if err != nil {
			return vm.UndefValue(), err
		}
		if len(items) >= vm.MaxArrayItems {
			return vm.UndefValue(), errJSONArrayLength
		}
		items = append(items, val)
		p.skipWS()
		if p.pos >= len(p.s) {
			return vm.UndefValue(), fmt.Errorf("unterminated array")
		}
		if p.s[p.pos] == ']' {
			p.pos++
			return p.v.NewArray(items), nil
		}
		if p.s[p.pos] != ',' {
			return vm.UndefValue(), fmt.Errorf("expected ',' or ']' at %d", p.pos)
		}
		p.pos++
	}
}

func (p *jsonParser) parseString() (string, error) {
	p.pos++ // skip opening '"'
	start := p.pos
	for p.pos < len(p.s) {
		c := p.s[p.pos]
		if c == '"' {
			out := p.s[start:p.pos]
			p.pos++
			return out, nil
		}
		if c == '\\' {
			return p.parseEscapedString(start)
		}
		if c < 0x20 {
			return "", fmt.Errorf("unescaped control char at %d", p.pos)
		}
		p.pos++
	}
	return "", fmt.Errorf("unterminated string")
}

func (p *jsonParser) parseEscapedString(start int) (string, error) {
	var sb strings.Builder
	sb.WriteString(p.s[start:p.pos])
	for p.pos < len(p.s) {
		c := p.s[p.pos]
		if c == '"' {
			p.pos++
			return sb.String(), nil
		}
		if c == '\\' {
			p.pos++
			if p.pos >= len(p.s) {
				return "", fmt.Errorf("unterminated escape")
			}
			switch p.s[p.pos] {
			case '"', '\\', '/':
				sb.WriteByte(p.s[p.pos])
			case 'b':
				sb.WriteByte('\b')
			case 'f':
				sb.WriteByte('\f')
			case 'n':
				sb.WriteByte('\n')
			case 'r':
				sb.WriteByte('\r')
			case 't':
				sb.WriteByte('\t')
			case 'u':
				if p.pos+4 >= len(p.s) {
					return "", fmt.Errorf("short unicode escape")
				}
				hexStr := p.s[p.pos+1 : p.pos+5]
				code, err := strconv.ParseUint(hexStr, 16, 16)
				if err != nil {
					return "", err
				}
				p.pos += 4
				sb.WriteRune(rune(code))
			default:
				return "", fmt.Errorf("invalid escape \\%c", p.s[p.pos])
			}
			p.pos++
			continue
		}
		sb.WriteByte(c)
		p.pos++
	}
	return "", fmt.Errorf("unterminated string")
}

func (p *jsonParser) parseNumber() (vm.Value, error) {
	start := p.pos
	isInt := true
	neg := false
	if p.pos < len(p.s) && p.s[p.pos] == '-' {
		neg = true
		p.pos++
	}
	if p.pos >= len(p.s) || p.s[p.pos] < '0' || p.s[p.pos] > '9' {
		return vm.UndefValue(), fmt.Errorf("invalid number at %d", start)
	}
	var iv int64
	digits := 0
	for p.pos < len(p.s) && p.s[p.pos] >= '0' && p.s[p.pos] <= '9' {
		iv = iv*10 + int64(p.s[p.pos]-'0')
		digits++
		p.pos++
	}
	if p.pos < len(p.s) && (p.s[p.pos] == '.' || p.s[p.pos] == 'e' || p.s[p.pos] == 'E') {
		isInt = false
		if p.s[p.pos] == '.' {
			p.pos++
			for p.pos < len(p.s) && p.s[p.pos] >= '0' && p.s[p.pos] <= '9' {
				p.pos++
			}
		}
		if p.pos < len(p.s) && (p.s[p.pos] == 'e' || p.s[p.pos] == 'E') {
			p.pos++
			if p.pos < len(p.s) && (p.s[p.pos] == '+' || p.s[p.pos] == '-') {
				p.pos++
			}
			for p.pos < len(p.s) && p.s[p.pos] >= '0' && p.s[p.pos] <= '9' {
				p.pos++
			}
		}
	}
	if isInt && digits <= 15 {
		if neg {
			iv = -iv
		}
		return vm.NumValue(float64(iv)), nil
	}
	f, err := strconv.ParseFloat(p.s[start:p.pos], 64)
	if err != nil {
		return vm.UndefValue(), err
	}
	return vm.NumValue(f), nil
}

func vmToGo(v *vm.Vm, val vm.Value, depth int) any {
	if depth > 32 {
		return nil
	}
	switch val.Kind {
	case vm.KindNull, vm.KindUndef, vm.KindUninit:
		return nil
	case vm.KindBool:
		return val.Bool
	case vm.KindNum:
		if math.IsNaN(val.Num) || math.IsInf(val.Num, 0) {
			return nil
		}
		return val.Num
	case vm.KindStr:
		return v.Text(val.Str)
	case vm.KindObj:
		obj := v.Heap.Get(val.Obj)
		if obj.Kind == vm.ObjArray {
			out := make([]any, len(obj.Items))
			for i, el := range obj.Items {
				out[i] = vmToGo(v, el, depth+1)
			}
			return out
		}
		m := make(map[string]any, len(obj.Props.List))
		for _, p := range obj.Props.List {
			if p.Flags&vm.PropDefault != 0 {
				m[v.Atoms.Text(p.Key)] = vmToGo(v, p.Value, depth+1)
			}
		}
		return m
	default:
		return nil
	}
}
