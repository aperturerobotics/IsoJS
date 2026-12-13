package object

import (
	"fmt"
	"strings"

	runtime "github.com/aperturerobotics/isojs/builtins/rt"
)

// ConsoleState holds per-VM console counters, timers, and group indentation.
type ConsoleState struct {
	// Counts maps console.count labels to their current counts.
	Counts map[string]float64
	// Timers maps console.time labels to their start times in milliseconds.
	Timers map[string]float64
	// Indent is the prefix added by console.group nesting.
	Indent string
}

// NewConsoleState initializes an empty ConsoleState.
func NewConsoleState() *ConsoleState {
	return &ConsoleState{
		Counts: make(map[string]float64),
		Timers: make(map[string]float64),
	}
}

func consoleState(vm *runtime.VM) *ConsoleState {
	if cs, ok := vm.ConsoleState.(*ConsoleState); ok && cs != nil {
		return cs
	}
	cs := NewConsoleState()
	vm.ConsoleState = cs
	return cs
}

func registerConsole(vm *runtime.VM) {
	// Register console methods on the global console object.
	c := vm.NewPlainObject()
	vm.DefineMethod(c, "log", 0, consoleLog)
	vm.DefineMethod(c, "info", 0, consoleLog)
	vm.DefineMethod(c, "debug", 0, consoleDebug)
	vm.DefineMethod(c, "warn", 0, consoleWarn)
	vm.DefineMethod(c, "error", 0, consoleError)
	vm.DefineMethod(c, "dir", 0, consoleDir)

	// Register counters, groups, assertions, tracing, tables, and timers.
	vm.DefineMethod(c, "count", 0, consoleCount)
	vm.DefineMethod(c, "countReset", 0, consoleCountReset)
	vm.DefineMethod(c, "group", 0, consoleGroup)
	vm.DefineMethod(c, "groupEnd", 0, consoleGroupEnd)
	vm.DefineMethod(c, "assert", 0, consoleAssert)

	// Install the assertion, tracing and timing methods.
	vm.DefineMethod(c, "trace", 0, consoleTrace)
	vm.DefineMethod(c, "table", 0, consoleTable)
	vm.DefineMethod(c, "time", 0, consoleTime)
	vm.DefineMethod(c, "timeLog", 0, consoleTimeLog)
	vm.DefineMethod(c, "timeEnd", 0, consoleTimeEnd)
	vm.DefineGlobal("console", runtime.ObjValue(c))
}

func pushLog(vm *runtime.VM, prefix, message string) runtime.Value {
	// Apply current group indentation at the start and after each JS line terminator.
	indent := ""
	if cs, ok := vm.ConsoleState.(*ConsoleState); ok && cs != nil {
		indent = cs.Indent
	}
	if indent == "" {
		vm.PushLogLine(prefix + message)
		return runtime.UndefValue()
	}

	// Re-apply the group indent after each line break in the message.
	var b strings.Builder
	b.WriteString(prefix)
	b.WriteString(indent)
	for _, r := range message {
		b.WriteRune(r)
		if r == '\n' || r == '\r' || r == 0x2028 || r == 0x2029 {
			b.WriteString(indent)
		}
	}
	vm.PushLogLine(b.String())
	return runtime.UndefValue()
}

func formatArgs(vm *runtime.VM, args []runtime.Value) string {
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = vm.FormatValue(a)
	}
	return strings.Join(parts, " ")
}

func consoleLog(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	return pushLog(vm, "", formatArgs(vm, args)), nil
}

func consoleDebug(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	return pushLog(vm, "[debug] ", formatArgs(vm, args)), nil
}

func consoleWarn(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	return pushLog(vm, "[warn] ", formatArgs(vm, args)), nil
}

func consoleError(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	return pushLog(vm, "[error] ", formatArgs(vm, args)), nil
}

func consoleDir(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	return pushLog(vm, "", vm.FormatValue(runtime.Arg(args, 0))), nil
}

func labelArg(args []runtime.Value) (string, error) {
	v := runtime.Arg(args, 0)
	if v.IsUndef() {
		return "default", nil
	}
	return runtime.StringOf(v)
}

func consoleCount(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Resolve the label and fetch the console state.
	label, err := labelArg(args)
	if err != nil {
		return runtime.UndefValue(), err
	}
	cs := consoleState(vm)
	cs.Counts[label]++
	return pushLog(vm, "", fmt.Sprintf("%s: %s", label, runtime.FormatNumber(cs.Counts[label]))), nil
}

func consoleCountReset(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	label, err := labelArg(args)
	if err != nil {
		return runtime.UndefValue(), err
	}
	delete(consoleState(vm).Counts, label)
	return runtime.UndefValue(), nil
}

func consoleGroup(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	if len(args) > 0 {
		pushLog(vm, "", formatArgs(vm, args))
	}
	cs := consoleState(vm)
	cs.Indent += "  "
	return runtime.UndefValue(), nil
}

func consoleGroupEnd(vm *runtime.VM, _ runtime.Value, _ []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	cs := consoleState(vm)
	if len(cs.Indent) >= 2 {
		cs.Indent = cs.Indent[:len(cs.Indent)-2]
	}
	return runtime.UndefValue(), nil
}

func consoleTime(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Resolve the label and read the start time from the host clock.
	label, err := labelArg(args)
	if err != nil {
		return runtime.UndefValue(), err
	}
	now := 0.0
	if vm.NowMS != nil {
		now = vm.NowMS()
	}
	consoleState(vm).Timers[label] = now
	return runtime.UndefValue(), nil
}

func consoleTimeEnd(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Emit elapsed milliseconds since console.time(label) and remove the timer.
	label, err := labelArg(args)
	if err != nil {
		return runtime.UndefValue(), err
	}
	cs := consoleState(vm)
	start, ok := cs.Timers[label]
	if !ok {
		return runtime.UndefValue(), nil
	}

	// Drop the timer and report the elapsed milliseconds.
	delete(cs.Timers, label)
	now := 0.0
	if vm.NowMS != nil {
		now = vm.NowMS()
	}
	return pushLog(vm, "", fmt.Sprintf("%s: %sms", label, runtime.FormatNumber(now-start))), nil
}

func consoleTimeLog(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Emit elapsed milliseconds without removing the timer, appending any extra arguments.
	label, err := labelArg(args)
	if err != nil {
		return runtime.UndefValue(), err
	}
	start, ok := consoleState(vm).Timers[label]
	if !ok {
		return runtime.UndefValue(), nil
	}

	// Compute elapsed duration and append optional extra arguments.
	now := 0.0
	if vm.NowMS != nil {
		now = vm.NowMS()
	}
	line := fmt.Sprintf("%s: %sms", label, runtime.FormatNumber(now-start))
	if len(args) > 1 {
		line += " " + formatArgs(vm, args[1:])
	}
	return pushLog(vm, "", line), nil
}

func consoleAssert(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Log an assertion failure message only when the first argument is falsy.
	if runtime.Arg(args, 0).Truthy() {
		return runtime.UndefValue(), nil
	}
	if len(args) > 1 {
		return pushLog(vm, "", "Assertion failed: "+formatArgs(vm, args[1:])), nil
	}
	return pushLog(vm, "", "Assertion failed"), nil
}

func consoleTrace(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	if len(args) > 0 {
		return pushLog(vm, "", "Trace: "+formatArgs(vm, args)), nil
	}
	return pushLog(vm, "", "Trace"), nil
}

func consoleTable(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Format tabular array/object data, or fall back to standard value formatting.
	v := runtime.Arg(args, 0)
	if !v.IsObj() {
		return pushLog(vm, "", vm.FormatValue(v)), nil
	}
	o := vm.Obj(v.Obj)
	var rows []string
	if o.Kind == runtime.ObjArray {
		for i, item := range o.ArrayItems {
			rows = append(rows, fmt.Sprintf("%d: %s", i, vm.FormatValue(item)))
		}
	} else {
		for _, p := range o.Props {
			if p.Flags&runtime.PropEnumerable != 0 {
				rows = append(rows, fmt.Sprintf("%s: %s", p.Key, vm.FormatValue(p.Value)))
			}
		}
	}
	return pushLog(vm, "", strings.Join(rows, "\n")), nil
}
