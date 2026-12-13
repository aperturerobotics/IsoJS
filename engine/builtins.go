package engine

import (
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/aperturerobotics/isojs/builtins/array"
	"github.com/aperturerobotics/isojs/builtins/bigint"
	"github.com/aperturerobotics/isojs/builtins/buffer"
	"github.com/aperturerobotics/isojs/builtins/bytes"
	"github.com/aperturerobotics/isojs/builtins/collections"
	"github.com/aperturerobotics/isojs/builtins/date"
	"github.com/aperturerobotics/isojs/builtins/iterator"
	"github.com/aperturerobotics/isojs/builtins/json"
	mathnum "github.com/aperturerobotics/isojs/builtins/mathnum"
	"github.com/aperturerobotics/isojs/builtins/object"
	strbuiltin "github.com/aperturerobotics/isojs/builtins/string"
	"github.com/aperturerobotics/isojs/builtins/uri"
	"github.com/aperturerobotics/isojs/builtins/web"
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

	// Standard VM-native built-in suites (URI, BigInt, Promise/Map/Set, TypedArrays/TextEncoder/TextDecoder, Buffer, Iterator).
	uri.Setup(v)
	bigint.Setup(v)
	collections.Setup(v)
	bytes.Setup(v)
	buffer.Setup(v)
	iterator.Setup(v)
	iterator.SetupHelpers(v)
	web.Setup(v)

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

	// Math, Number, Number.prototype, parseInt, parseFloat, isNaN, isFinite
	mathnum.Install(v)

	// JSON
	json.Install(v)

	// Object, Array, String, Function, Number, Boolean, Date, RegExp, Errors, WeakMap
	object.Install(v)
	object.InstallFunction(v)
	object.InstallSymbol(v)
	date.Install(v)
	array.Setup(v)
	strbuiltin.Install(v)
	installBoolean(setGlobal, v)
	object.InstallErrors(v)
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

func installBoolean(setGlobal func(string, vm.Value), v *vm.Vm) {
	boolCtor := v.NewNativeFunc("Boolean", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		if len(args) == 0 {
			return vm.Ok(vm.BoolValue(false))
		}
		return vm.Ok(vm.BoolValue(vmInst.Truthy(args[0])))
	})
	setGlobal("Boolean", boolCtor)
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
		return vm.NumToString(val.Num)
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
			if in, ok := obj.Data.(vm.Inspected); ok {
				return in.JSInspect(v)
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

// dateHostText returns a Date's host form, as psychoscript's result JSON
// gives it: ok reports whether val is a Date, valid whether its time is
// finite, and text is its ISO string when valid. core.HostValue has no Date
// kind, so a Date crosses to the host as this text or null.
func dateHostText(v *vm.Vm, val vm.Value) (text string, valid, ok bool) {
	d := v.DateOf(val)
	if d == nil {
		return "", false, false
	}
	if math.IsNaN(d.Time) || math.IsInf(d.Time, 0) {
		return "", false, true
	}
	return date.ISOString(d.Time), true, true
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
		if text, valid, ok := dateHostText(v, val); ok {
			if !valid {
				return nil
			}
			return text
		}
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
