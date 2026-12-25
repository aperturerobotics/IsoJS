package conformance

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/aperturerobotics/isojs/compiler"
	"github.com/aperturerobotics/isojs/core"
	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// runTimeoutMS bounds one IsoJS run inside the VM, matching the reference
// runner's limit. Both count the run's thread CPU time, so a loaded machine
// does not time a case out.
const runTimeoutMS = 5000 * slowdown

// gcMode, from ISOJS_GC, turns on the VM collector for every run: "on"
// collects as Limits.Collect paces it, "free" collects at every safe point
// that allocated since the last, and "ruin" does the same but ruins what a
// collection misses instead of freeing it, so a root the collector misses
// shows as a failed case rather than as one object turning into another.
// A case with a leading `// gc: on` line collects in every mode, since it
// passes only when slots are reused; ruin mode runs it in free mode.
// psychoscript, which always collects, ignores the line.
var gcMode = os.Getenv("ISOJS_GC")

// RunIsoJS compiles and runs source as a program body on a fresh IsoJS VM and
// gives its output in the conformance format.
//
// It drives the compiler and VM directly rather than engine.Execute, which
// rewrites the source through the REPL wrapper.
func RunIsoJS(source string) string { return runIsoJS(source, engine.LaunchInline) }

// runIsoJS is RunIsoJS starting asynchronous host calls with launch.
func runIsoJS(source string, launch engine.Launcher) string {
	// Read the case's limits and whether it needs the collector.
	timeout := uint64(runTimeoutMS)
	limits := vm.Limits{TimeoutMS: &timeout, Clock: vm.ClockThreadCPU}
	applyFixtureLimits(source, &limits)
	gcCase := leadingDirective(source, "// gc: on")
	limits.Collect = gcMode != "" || gcCase

	// Build a fresh VM whose console writes to the capture buffer.
	var logs bytes.Buffer
	v := engine.NewBuiltinsVM(limits, &logs, nil)
	if c := parseFixtureClock(source); c != nil {
		v.DateClock = c
	}
	installFixtureGlobals(v, parseFixtureGlobals(source))

	// Give the program the host fixture when it asks for it. RunIsoJS runs
	// async calls at launch so their settling order is deterministic.
	ctx := context.Background()
	b := engine.NewHostBoundary(ctx, v, launch)
	if hostFixtureEnabled(source) {
		if err := b.Install("host", hostFixture()); err != nil {
			panic(err)
		}
	}

	// Compile the program under psychoscript's default source cap and load
	// it into the VM.
	atoms := compiler.NewStrings()
	cerr := compiler.CheckSourceSize(source, compiler.DefaultMaxSourceBytes)
	var prog *compiler.Program
	if cerr == nil {
		prog, cerr = compiler.Compile(source, leadingDirective(source, "// lang: typescript"), atoms)
	}
	if cerr != nil {
		d := engine.CompileDiagnostic(source, cerr)
		return format(&logs, "!! "+syntaxFailure(d.Location, d.Message))
	}
	proto, err := engine.AppendProgram(v, prog, atoms)
	if err != nil {
		return format(&logs, "!! syntax")
	}

	// Run the entry function, then its promise jobs and host settlements
	// until its promise settles; jobs queued past that never run, as in
	// psychoscript.
	entry := vm.NewObj(v.Realm.FunctionProto, vm.ObjClosure)
	entry.SetClosure(&vm.ClosureData{Proto: proto, Home: vm.NoID})
	var res, drove vm.Res
	if gcMode == "free" || gcMode == "ruin" {
		v.StressCollect(gcMode == "ruin" && !gcCase)
	}
	v.Pinned(func() {
		v.HostSafe(func() {
			res = v.Call(vm.ObjValue(v.Alloc(entry)), vm.UndefValue(), nil)
			if res.IsErr || res.Value.Kind != vm.KindObj {
				return
			}
			for {
				drove = v.DriveUntil(res.Value.Obj())
				if drove.IsErr || !v.Host.Waiting() {
					return
				}
				if err := b.Wait(ctx); err != nil {
					panic(err)
				}
			}
		})
	})
	if _, err := v.CollectStats(); err != nil {
		return format(&logs, "!! collector: "+err.Error())
	}
	if res.IsErr {
		return format(&logs, "!! "+thrownKind(v, res.Err))
	}
	if drove.IsErr || v.Fatal != nil {
		if v.Fatal != nil {
			return format(&logs, "!! "+thrownKind(v, vm.UndefValue()))
		}
		return format(&logs, "!! "+thrownKind(v, drove.Err))
	}

	// Settle the entry's promise, which every program returns, to the
	// program's result.
	val := res.Value
	if val.Kind == vm.KindObj {
		if pd := v.Heap.Get(val.Obj()).Promise(); pd != nil {
			switch pd.Status {
			case vm.PromiseFulfilled:
				val = pd.Value
			case vm.PromiseRejected:
				return format(&logs, "!! "+thrownKind(v, pd.Value))
			default:
				return format(&logs, "!! "+thrownKind(v, v.NeverSettlesError()))
			}
		}
	}

	// Cross the result to the host as JSON, settling a thenable result first.
	h, err := engine.CrossResult(v, val, func(p vm.Id) error {
		// Drive the jobs, waiting on the host while the program does.
		var err error
		v.Pinned(func() {
			for {
				drove := v.DriveUntil(p)
				if drove.IsErr {
					err = v.Throw(drove.Err)
					return
				}
				if v.Fatal != nil || !v.Host.Waiting() {
					return
				}
				if err = b.Wait(ctx); err != nil {
					return
				}
			}
		})
		return err
	})
	if err != nil {
		return format(&logs, "!! "+thrownKind(v, v.ErrorValue(err)))
	}

	// A result whose JSON is null, such as null, NaN or Infinity, prints
	// nothing, as psychoscript's harness skips a null outcome.json().
	text := core.Data{Value: h}.ToJSONString()
	if text == "null" {
		return format(&logs, "")
	}
	return format(&logs, "=> "+text)
}

// syntaxFailure names a syntax failure with its location, or - when it has
// none, and its message on one line, as the reference runner records it.
func syntaxFailure(loc *core.Location, msg string) string {
	at := "-"
	if loc != nil {
		at = fmt.Sprintf("%d:%d", loc.Line, loc.Column)
	}
	return "syntax " + at + " " + strings.ReplaceAll(msg, "\n", `\n`)
}

// unsupportedFailure gives a thrown unsupported syntax failure as the
// reference runner records it: the stack, located at its innermost frame.
func unsupportedFailure(v *vm.Vm, thrown vm.Value) string {
	stack := v.GetObj(thrown.Obj(), v.Atoms.Intern("stack"))
	if stack.Kind != vm.KindStr {
		return syntaxFailure(nil, v.Heap.Get(thrown.Obj()).Failure().Message)
	}
	text := v.Text(stack.Str())
	return syntaxFailure(frameLocation(text), text)
}

// frameLocation reads the <program>:line:column of the first frame in a
// stack, or nil when it names none.
func frameLocation(stack string) *core.Location {
	// The first <program>: names the innermost frame.
	_, rest, ok := strings.Cut(stack, "<program>:")
	if !ok {
		return nil
	}

	// Read the line and column that follow it.
	var loc core.Location
	if _, err := fmt.Sscanf(rest, "%d:%d", &loc.Line, &loc.Column); err != nil {
		return nil
	}
	return &loc
}

// TimeIsoJS runs source n times on fresh VMs and gives each run's wall time.
func TimeIsoJS(source string, n int) []time.Duration {
	out := make([]time.Duration, n)
	for i := range out {
		start := time.Now()
		RunIsoJS(source)
		out[i] = time.Since(start)
	}
	return out
}

// thrownKind names a thrown value: its error name, or `value` for a non-error.
// A run the VM ended for exceeding its time limit is `timeout`, as the
// reference runner reports TimeoutExceeded, and one it ended at its live
// object or string limit names that diagnostic kind.
func thrownKind(v *vm.Vm, thrown vm.Value) string {
	// Name a VM limit stop first: its thrown value is not an error object.
	if v.Fatal != nil {
		switch v.Fatal.Kind {
		case vm.DiagnosticTimeoutExceeded:
			return "timeout"
		case vm.DiagnosticObjectLimitExceeded:
			return "ObjectLimitExceeded"
		case vm.DiagnosticStringLimitExceeded:
			return "StringLimitExceeded"
		case vm.DiagnosticSliceExceeded:
			return "SliceExceeded"
		case vm.DiagnosticStepExceeded:
			return "StepExceeded"
		case vm.DiagnosticMemoryLimitExceeded:
			return "MemoryLimitExceeded"
		}
	}
	if thrown.Kind != vm.KindObj {
		return "value"
	}

	// A failure names its diagnostic kind as the reference runner's failure
	// does: a syntax kind with its location and message, a timeout as
	// timeout, an execution failure by its error name below, and any other
	// kind by its Debug form. ParseError, ResultLimitExceeded and Truncated
	// have no VM kind and arrive as host kinds of those names.
	if f := v.Heap.Get(thrown.Obj()).Failure(); f != nil {
		switch f.Kind {
		case vm.DiagnosticHost:
			switch f.Name {
			case "ParseError":
				return unsupportedFailure(v, thrown)
			case "ResultLimitExceeded", "Truncated":
				return f.Name
			}
			return "Host(\"" + f.Name + "\")"
		case vm.DiagnosticInvalidDataValue:
			return "InvalidDataValue"
		case vm.DiagnosticUnsupportedSyntax:
			return unsupportedFailure(v, thrown)
		case vm.DiagnosticTimeoutExceeded:
			return "timeout"
		case vm.DiagnosticSliceExceeded:
			return "SliceExceeded"
		case vm.DiagnosticStepExceeded:
			return "StepExceeded"
		case vm.DiagnosticObjectLimitExceeded:
			return "ObjectLimitExceeded"
		case vm.DiagnosticStringLimitExceeded:
			return "StringLimitExceeded"
		case vm.DiagnosticMemoryLimitExceeded:
			return "MemoryLimitExceeded"
		}
	}
	name := v.GetObj(thrown.Obj(), v.Atoms.Intern("name"))
	if name.Kind != vm.KindStr {
		return "value"
	}
	s := v.Text(name.Str())
	if !strings.HasSuffix(s, "Error") {
		return "value"
	}

	// Report a VM timeout as its own kind.
	msg := v.GetObj(thrown.Obj(), v.Atoms.Intern("message"))
	if msg.Kind == vm.KindStr && strings.Contains(v.Text(msg.Str()), "timed out") {
		return "timeout"
	}
	return s
}

// format joins the captured log lines and a trailing result line.
func format(logs *bytes.Buffer, tail string) string {
	// Append the tail line after the logs, keeping one line per entry.
	var b strings.Builder
	b.WriteString(logs.String())
	if b.Len() > 0 && !strings.HasSuffix(b.String(), "\n") {
		b.WriteByte('\n')
	}
	if tail != "" {
		b.WriteString(tail)
		b.WriteByte('\n')
	}

	// Give an empty output one blank line, as the reference runner does.
	if b.Len() == 0 {
		return "\n"
	}
	return b.String()
}
