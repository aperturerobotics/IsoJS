package runtime

import (
	"context"
	"io"
	"strings"

	"github.com/aperturerobotics/isojs/compiler"
	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// Program holds a prepared run ready for synchronous or asynchronous execution.
type Program struct {
	rt      Runtime
	source  string
	options ProgramOptions
	run     *Run
}

// Run executes the prepared program synchronously on isojs/engine and isojs/vm.
func (p *Program) Run() Outcome {
	// Validate size and emptiness via CompileWith before spinning up a session.
	_, err := p.rt.CompileWith(p.source, NewCompileOptions().Typescript(p.options.typescript))
	if err != nil {
		diag := err.(Diagnostic)
		return Outcome{
			Result:   NullData(),
			Err:      &diag,
			Metadata: p.run.Metadata(),
		}
	}

	// Build a real engine.Session with configured limits and bindings.
	cfg := p.rt.ensured()
	lim := vm.Limits{
		TimeoutMS:    cfg.limits.TimeoutMS,
		MaxHeapBytes: cfg.limits.MaxHeapBytes,
		MaxSteps:     cfg.limits.MaxSteps,
		Collect:      true,
	}
	sess := engine.NewSessionWithConfig(engine.SessionConfig{
		Stdout: io.Discard,
		Stderr: io.Discard,
		Limits: lim,
	})
	for _, g := range p.rt.GlobalsFor(p.run) {
		sess.SetGlobal(g.Name, engine.GoToVM(sess.VM(), g.Value.Data.ToJSON()))
	}
	for _, b := range p.options.bindings {
		sess.SetGlobal(b.Name.ToStringLossy(), engine.GoToVM(sess.VM(), b.Value.ToJSON()))
	}

	// Execute the source on the real VM and translate its result to Data.
	val, runErr := evalRuntimeSource(sess, p.source, p.options.typescript)
	if runErr != nil {
		diag := Diagnostic{
			Kind:    DiagnosticRuntime,
			Message: NewHostString(runErr.Error()),
		}
		return Outcome{
			Result:   NullData(),
			Err:      &diag,
			Metadata: p.run.Metadata(),
		}
	}
	return Outcome{
		Result:   goToData(engine.VMToGo(sess.VM(), val)),
		Metadata: p.run.Metadata(),
	}
}

// RunAsync executes the prepared program, returning ErrInterrupted if ctx is canceled.
func (p *Program) RunAsync(ctx context.Context) (Outcome, error) {
	if err := ctx.Err(); err != nil {
		return Outcome{}, ErrInterrupted
	}
	return p.Run(), nil
}

func evalRuntimeSource(sess *engine.Session, source string, typescript bool) (vm.Value, error) {
	// Route ES modules through ImportModule and plain JS through Eval.
	trimmed := strings.TrimSpace(source)
	if strings.HasPrefix(trimmed, "export ") || strings.HasPrefix(trimmed, "import ") {
		sess.SetModuleResolver(func(_, _ string) (engine.ModuleSource, error) {
			return engine.ModuleSource{ID: "<entry>", Source: trimmed, TypeScript: typescript}, nil
		})
		return sess.ImportModule(context.Background(), "<entry>")
	}
	if !typescript {
		return sess.Eval(trimmed)
	}

	// Compile TypeScript source into bytecode.
	v := sess.VM()
	atoms := compiler.NewStrings()
	prog, cerr := compiler.CompileContext(context.Background(), trimmed, atoms, compiler.Options{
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

	// Execute the entry closure, drain microtasks, and unwrap any entry promise.
	var out vm.Value
	var runErr error
	v.StartRun()
	v.HostSafe(func() {
		// Call the entry closure and surface any thrown error.
		res := v.Call(entry, vm.UndefValue(), nil)
		if res.IsErr {
			runErr = &engine.JSError{Message: engine.FormatValue(v, res.Err)}
			return
		}

		// Keep out rooted while draining microtasks, then unwrap any entry promise.
		out = res.Value
		mark := v.Hold(out)
		jerr := v.RunJobs()
		v.Release(mark)
		if jerr != nil {
			runErr = jerr
			return
		}
		if out.Kind == vm.KindObj {
			if pd := v.Heap.Get(out.Obj()).Promise(); pd != nil {
				switch pd.Status {
				case vm.PromiseFulfilled:
					out = pd.Value
				case vm.PromiseRejected:
					runErr = &engine.JSError{Message: engine.FormatValue(v, pd.Value)}
				}
			}
		}
	})
	if runErr != nil {
		return vm.UndefValue(), runErr
	}
	return out, nil
}

func goToData(raw any) Data {
	switch v := raw.(type) {
	case nil:
		return NullData()
	case bool:
		return BoolData(v)
	case float64:
		return NumberData(v)
	case int:
		return NumberData(float64(v))
	case int64:
		return NumberData(float64(v))
	case string:
		return StringData(v)
	case []any:
		items := make([]Data, len(v))
		for i, el := range v {
			items[i] = goToData(el)
		}
		return Data{Kind: DataArray, Array: items}
	case map[string]any:
		entries := make([]DataEntry, 0, len(v))
		for k, el := range v {
			entries = append(entries, DataEntry{
				Key:   NewHostString(k),
				Value: goToData(el),
			})
		}
		return Data{Kind: DataObject, Object: entries}
	default:
		return NullData()
	}
}
