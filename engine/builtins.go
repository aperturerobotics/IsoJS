package engine

import (
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/aperturerobotics/isojs/builtins/array"
	"github.com/aperturerobotics/isojs/builtins/bigint"
	"github.com/aperturerobotics/isojs/builtins/buffer"
	"github.com/aperturerobotics/isojs/builtins/bytes"
	"github.com/aperturerobotics/isojs/builtins/collections"
	"github.com/aperturerobotics/isojs/builtins/console"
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
	// Stdout receives console output other than warnings and errors.
	Stdout io.Writer
	// Stderr receives console.warn and console.error; nil means Stdout.
	Stderr io.Writer
	// OmitGlobalThis is ignored: isojs never defines globalThis, as
	// psychoscript does not. It is kept so existing callers still compile.
	//
	// Deprecated: isojs never defines globalThis.
	OmitGlobalThis bool
}

// InstallBuiltins populates the standard JavaScript globals and prototypes on v.
func InstallBuiltins(v *vm.Vm, stdout io.Writer) {
	InstallBuiltinsWithConfig(v, BuiltinsConfig{Stdout: stdout})
}

// consoleSink writes each console line whole with its level prefix kept,
// warn and error lines to stderr and the rest to stdout.
func consoleSink(stdout, stderr io.Writer) console.Sink {
	return func(prefix, line string) {
		dst := stdout
		if prefix == "[warn] " || prefix == "[error] " {
			dst = stderr
		}
		fmt.Fprintln(dst, line)
	}
}

// builtinsTemplate is a VM with the standard built-ins installed and nothing
// run, built once per process; NewSessionWithConfig clones it rather than
// installing the built-ins into each session. It meters its heap with no
// effective limit so that a metered clone starts with the debt installing
// charged, as a session that installed its own built-ins does. Its console
// writes nowhere; each clone rebinds its own.
var builtinsTemplate = sync.OnceValue(func() *vm.Vm {
	// Install into a fresh VM whose only session state is the console sink.
	noLimit := uint64(math.MaxUint64)
	v := vm.New(vm.RunHost{}, vm.Limits{MaxHeapBytes: &noLimit}, vm.NewStrings())
	InstallBuiltinsWithConfig(v, BuiltinsConfig{Stdout: io.Discard})
	return v
})

// NewBuiltinsVM returns a VM for limits with the standard built-ins
// installed and its console writing to stdout and stderr (stderr nil means
// stdout): the state vm.New and InstallBuiltinsWithConfig give, built by
// copying one process-wide template instead of installing again.
func NewBuiltinsVM(limits vm.Limits, stdout, stderr io.Writer) *vm.Vm {
	v, _ := newBuiltinsVM(limits, stdout, stderr)
	return v
}

// newBuiltinsVM is NewBuiltinsVM, and also returns the VM's module loader.
func newBuiltinsVM(limits vm.Limits, stdout, stderr io.Writer) (*vm.Vm, *moduleLoader) {
	// Copy the template, then give the copy its own console state.
	if stderr == nil {
		stderr = stdout
	}
	v := builtinsTemplate().Clone(vm.RunHost{}, limits)
	console.Rebind(v, consoleSink(stdout, stderr))
	return v, rebindModules(v)
}

// InstallBuiltinsWithConfig populates standard JS globals and prototypes on v
// with separate stdout and stderr writers.
func InstallBuiltinsWithConfig(v *vm.Vm, cfg BuiltinsConfig) {
	// Default the output writers and define the helper that sets a global in all
	// of its tables.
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

	// console writes each line whole, its level prefix kept; warn and error
	// lines go to stderr.
	console.Setup(v, consoleSink(stdout, stderr))

	// Math, Number, Number.prototype, parseInt, parseFloat, isNaN, isFinite
	mathnum.Install(v)

	// JSON
	json.Install(v)

	// Object, Array, String, Function, Number, Boolean, Date, RegExp, Errors
	object.Install(v)
	object.InstallFunction(v)
	object.InstallSymbol(v)
	date.Install(v)

	// Install the array, string, boolean, error and extended builtins.
	array.Setup(v)
	strbuiltin.Install(v)
	installBoolean(v)
	object.InstallErrors(v)
	installModules(v)
	installFromAsync(v)

	// What is installed so far is the built-ins, which count nothing toward
	// the heap.
	v.SealBuiltins()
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
		return strconv.Quote(v.Text(val.Str()))
	case vm.KindBigInt:
		return v.BigOf(val).String() + "n"
	case vm.KindObj:
		obj := v.Heap.Get(val.Obj())
		switch obj.Kind {
		case vm.ObjClosure:
			if obj.Closure() != nil && obj.Closure().Proto != nil {
				name := v.Atoms.Text(obj.Closure().Proto.Name)
				if name != "" {
					return fmt.Sprintf("[Function: %s]", name)
				}
			}
			return "[Function (anonymous)]"
		case vm.ObjNative:
			if obj.Native() != nil && obj.Native().Name != "" {
				return fmt.Sprintf("[Function: %s]", obj.Native().Name)
			}
			return "[Function (native)]"
		case vm.ObjArray:
			parts := make([]string, len(obj.Items))
			for i, el := range obj.Items {
				parts[i] = formatValueDepth(v, el, depth+1)
			}
			return "[ " + strings.Join(parts, ", ") + " ]"
		default:
			if obj.Failure() != nil {
				return obj.Failure().Message
			}
			if in, ok := obj.Data().(vm.Inspected); ok {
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

// vmToGo converts val, found depth levels down, into a standard Go value: nil,
// bool, float64, string, []any or map[string]any, and with views set a byte
// view into a []byte copy of its bytes. Past 32 levels it gives nil.
func vmToGo(v *vm.Vm, val vm.Value, views bool, depth int) any {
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
		return v.Text(val.Str())
	case vm.KindObj:
		if text, valid, ok := dateHostText(v, val); ok {
			if !valid {
				return nil
			}
			return text
		}
		obj := v.Heap.Get(val.Obj())
		if b := obj.Bytes(); views && obj.Kind == vm.ObjBytes && b != nil && b.Store != vm.NoID {
			buf := v.Heap.Get(b.Store).Storage()
			if end := min(b.Start+b.Len, len(buf)); b.Start >= 0 && b.Start <= end {
				return append(make([]byte, 0, end-b.Start), buf[b.Start:end]...)
			}
		}
		if obj.Kind == vm.ObjArray {
			out := make([]any, len(obj.Items))
			for i, el := range obj.Items {
				out[i] = vmToGo(v, el, views, depth+1)
			}
			return out
		}
		m := make(map[string]any, len(obj.Props.List))
		for _, p := range obj.Props.List {
			if p.Flags&vm.PropDefault != 0 {
				m[v.Atoms.Text(p.Key)] = vmToGo(v, p.Value, views, depth+1)
			}
		}
		return m
	default:
		return nil
	}
}
