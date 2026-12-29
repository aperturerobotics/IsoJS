package program

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/aperturerobotics/isojs/compiler"
	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// engineLogBuffer captures console lines written by an engine.Session.
type engineLogBuffer struct {
	mtx sync.Mutex
	buf bytes.Buffer
}

// Write appends p to the captured console output buffer.
func (b *engineLogBuffer) Write(p []byte) (int, error) {
	b.mtx.Lock()
	b.buf.Write(p)
	b.mtx.Unlock()
	return len(p), nil
}

func (b *engineLogBuffer) takeLines() []string {
	// Drain buffered text under the lock.
	b.mtx.Lock()
	text := b.buf.String()
	b.buf.Reset()
	b.mtx.Unlock()

	// Split non-empty output into individual lines.
	if text == "" {
		return nil
	}
	text = strings.TrimSuffix(text, "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

func buildEngineLimits(opts *ProgramOptions) vm.Limits {
	// Start with collection enabled and apply optional timeout and step bounds.
	lim := vm.Limits{Collect: true}
	if opts == nil {
		return lim
	}
	if opts.TimeoutMS > 0 {
		ms := uint64(opts.TimeoutMS)
		lim.TimeoutMS = &ms
	}
	if opts.MaxSteps > 0 {
		steps := uint64(opts.MaxSteps)
		lim.MaxSteps = &steps
	}
	return lim
}

func compileCheck(code Code) *Outcome {
	// Allow empty source and enforce the compiler source size cap.
	trimmed := strings.TrimSpace(code.Source)
	if trimmed == "" {
		return nil
	}
	if cerr := compiler.CheckSourceSize(code.Source, compiler.DefaultMaxSourceBytes); cerr != nil {
		return &Outcome{
			Err: &Diagnostic{
				Kind:    DiagnosticCompileError,
				Message: cerr.Message,
			},
		}
	}

	// Parse and compile to catch syntax errors before execution begins.
	atoms := compiler.NewStrings()
	opt := compiler.Options{TypeScript: code.TypeScript, Session: true}
	if _, cerr := compiler.CompileContext(context.Background(), trimmed, atoms, opt); cerr != nil {
		return &Outcome{
			Err: &Diagnostic{
				Kind:    DiagnosticCompileError,
				Message: cerr.Message,
			},
		}
	}
	return nil
}

func newEngineVM(code Code, opts *ProgramOptions) (*VM, *Outcome) {
	// Validate syntax eagerly so compile errors report before execution starts.
	if failed := compileCheck(code); failed != nil {
		return nil, failed
	}

	// Build the single real engine.Session + vm.Vm with captured console logs.
	logs := &engineLogBuffer{}
	sess := engine.NewSessionWithConfig(engine.SessionConfig{
		Stdout: logs,
		Stderr: logs,
		Limits: buildEngineLimits(opts),
	})
	pvm := &VM{
		EngineSession: sess,
	}
	if opts != nil && opts.TimeoutMS > 0 {
		ms := uint64(opts.TimeoutMS)
		pvm.Limits.TimeoutMS = &ms
	}

	// Wire VM lifecycle hooks directly onto the real engine.Session and vm.Vm.
	pvm.CallMainFn = func(v *VM, _ int) {
		runEngineSource(v, code, logs)
	}
	pvm.GCPointFn = func(v *VM) {
		if v.EngineSession != nil {
			inner := v.EngineSession.VM()
			inner.HostSafe(inner.CollectBetweenRuns)
		}
	}
	pvm.GCIdleFn = func(v *VM) {
		if v.EngineSession != nil {
			inner := v.EngineSession.VM()
			inner.HostSafe(inner.CollectBetweenRuns)
		}
	}
	return pvm, nil
}

func newEngineVMForRestore(header SnapshotHeader) *VM {
	// Create a fresh engine.Session ready to receive restored snapshot state.
	logs := &engineLogBuffer{}
	sess := engine.NewSessionWithConfig(engine.SessionConfig{
		Stdout: logs,
		Stderr: logs,
		Limits: vm.Limits{Collect: true},
	})
	pvm := &VM{
		EngineSession: sess,
	}
	if header.IsSession {
		pvm.Session = &SessionState{}
	}

	// Attach GC hooks to the restored session VM.
	pvm.GCPointFn = func(v *VM) {
		if v.EngineSession != nil {
			inner := v.EngineSession.VM()
			inner.HostSafe(inner.CollectBetweenRuns)
		}
	}
	pvm.GCIdleFn = func(v *VM) {
		if v.EngineSession != nil {
			inner := v.EngineSession.VM()
			inner.HostSafe(inner.CollectBetweenRuns)
		}
	}
	return pvm
}

func runEngineSource(pvm *VM, code Code, logs *engineLogBuffer) {
	// Short-circuit blank source without executing.
	trimmed := strings.TrimSpace(code.Source)
	if trimmed == "" {
		pvm.Outcome = &Outcome{Logs: logs.takeLines(), Metadata: pvm.Host.Metadata()}
		return
	}

	// Execute JavaScript or TypeScript on the real engine.Session.
	sess := pvm.EngineSession
	var (
		val vm.Value
		err error
	)
	if code.TypeScript {
		val, err = evalTypeScript(sess, trimmed)
	} else {
		val, err = sess.Eval(trimmed)
	}

	// Convert errors or values into the final Outcome.
	if err != nil {
		diag := diagnosticFromEngineError(sess.VM(), err)
		pvm.Outcome = &Outcome{
			Err:      diag,
			Logs:     logs.takeLines(),
			Metadata: pvm.Host.Metadata(),
		}
		return
	}
	pvm.Outcome = &Outcome{
		Value:    engine.VMToGo(sess.VM(), val),
		Logs:     logs.takeLines(),
		Metadata: pvm.Host.Metadata(),
	}
}

func evalTypeScript(sess *engine.Session, source string) (vm.Value, error) {
	// Erase TypeScript annotations and compile into bytecode.
	v := sess.VM()
	atoms := compiler.NewStrings()
	prog, cerr := compiler.CompileContext(context.Background(), source, atoms, compiler.Options{
		TypeScript: true,
		Session:    true,
	})
	if cerr != nil {
		return vm.UndefValue(), &engine.JSError{Name: "SyntaxError", Message: cerr.Message}
	}

	// Load the compiled prototype and wrap it in an entry closure.
	entryProto, err := engine.AppendProgram(v, prog, atoms)
	if err != nil {
		return vm.UndefValue(), err
	}
	obj := vm.NewObj(v.Realm.FunctionProto, vm.ObjClosure)
	obj.SetClosure(&vm.ClosureData{Proto: entryProto, Home: vm.NoID})
	entry := vm.ObjValue(v.Alloc(obj))

	// Call the entry closure under HostSafe, drain jobs, and unwrap any promise.
	var out vm.Value
	var runErr error
	v.StartRun()
	v.HostSafe(func() {
		// Execute the compiled entry closure and check for throws or fatal limits.
		res := v.Call(entry, vm.UndefValue(), nil)
		if res.IsErr {
			if v.Fatal != nil {
				runErr = errors.New(v.Fatal.Message)
				return
			}
			runErr = &engine.JSError{Message: engine.FormatValue(v, res.Err)}
			return
		}

		// Keep out rooted while draining queued microtasks.
		out = res.Value
		mark := v.Hold(out)
		jerr := v.RunJobs()
		v.Release(mark)
		if jerr != nil {
			runErr = jerr
			return
		}

		// Unwrap the entry promise returned by async top-level wrappers.
		out, runErr = unwrapEntryPromise(v, out)
	})
	if runErr != nil {
		return vm.UndefValue(), runErr
	}
	return out, nil
}

func unwrapEntryPromise(v *vm.Vm, val vm.Value) (vm.Value, error) {
	if val.Kind != vm.KindObj {
		return val, nil
	}
	pd := v.Heap.Get(val.Obj()).Promise()
	if pd == nil {
		return val, nil
	}
	switch pd.Status {
	case vm.PromiseFulfilled:
		return pd.Value, nil
	case vm.PromiseRejected:
		return vm.UndefValue(), &engine.JSError{Message: engine.FormatValue(v, pd.Value)}
	default:
		return val, nil
	}
}

func diagnosticFromEngineError(v *vm.Vm, err error) *Diagnostic {
	if v != nil && v.Fatal != nil {
		kind := DiagnosticExecutionFailure
		switch v.Fatal.Kind {
		case vm.DiagnosticTimeoutExceeded:
			kind = DiagnosticTimeout
		case vm.DiagnosticMemoryLimitExceeded:
			kind = DiagnosticMemoryLimitExceeded
		}
		return &Diagnostic{Kind: kind, Message: v.Fatal.Message}
	}
	if je, ok := errors.AsType[*engine.JSError](err); ok && je != nil && je.Name == "SyntaxError" {
		return &Diagnostic{Kind: DiagnosticCompileError, Message: je.Error()}
	}
	return &Diagnostic{Kind: DiagnosticExecutionFailure, Message: err.Error()}
}
