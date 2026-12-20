package engine

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/aperturerobotics/isojs/compiler"
	"github.com/aperturerobotics/isojs/vm"
)

// SessionConfig configures a persistent IsoJS Session.
type SessionConfig struct {
	// Stdout receives console output other than warnings and errors.
	Stdout io.Writer
	// Stderr receives console.warn and console.error; nil means Stdout.
	Stderr io.Writer
	// Limits bounds the session VM's heap and run time. The zero value sets no
	// limits; vm.DefaultLimits gives bounds for untrusted code. Each Eval,
	// EvalProgram and ExecuteProgram call is a run: the timeout and step cap
	// restart for it, while the heap cap covers the session's whole life.
	Limits vm.Limits
	// OmitGlobalThis is ignored: isojs never defines globalThis, as
	// psychoscript does not. It is kept so existing callers still compile.
	//
	// Deprecated: isojs never defines globalThis.
	OmitGlobalThis bool
	// DefineGlobalThis installs a persistent globalThis object on the session
	// when true, for standard-JS bundles (such as the TypeScript compiler)
	// that publish exports onto globalThis. Defaults to false.
	DefineGlobalThis bool
	// ModuleResolver resolves ES module specifiers for ImportModule and
	// import/export statements inside ES modules.
	ModuleResolver ModuleResolver
	// AllowDynamicFunction enables runtime compilation via new Function(...)
	// and new AsyncFunction(...) (e.g. for Vite's ESModulesEvaluator).
	// Defaults to false.
	AllowDynamicFunction bool
}

type asyncSettlement struct {
	promiseID vm.Id
	settle    func(*vm.Vm) (val vm.Value, errVal vm.Value, isErr bool)
}

// NewSessionWithConfig creates a fresh persistent JS execution session with
// explicit limits, separate stdout/stderr writers, and confinement options.
func NewSessionWithConfig(cfg SessionConfig) *Session {
	// Default the output writers, clone a VM with the builtins installed, then
	// build the session.
	if cfg.Stdout == nil {
		cfg.Stdout = os.Stdout
	}
	if cfg.Stderr == nil {
		cfg.Stderr = cfg.Stdout
	}
	v := NewBuiltinsVM(cfg.Limits, cfg.Stdout, cfg.Stderr)
	s := &Session{
		vm:             v,
		stdout:         cfg.Stdout,
		stderr:         cfg.Stderr,
		vars:           make(map[string]vm.Value),
		settleCh:       make(chan asyncSettlement, 64),
		pendingAsync:   make(map[vm.Id]struct{}),
		natives:        make(map[string]vm.NativeFn),
		moduleResolver: cfg.ModuleResolver,
		esmModules:     make(map[string]*esmRecord),
	}
	v.AddRoots(s.roots)
	if cfg.DefineGlobalThis {
		gtID := v.NewObject()
		v.GlobalObj = gtID
		for k, val := range v.GlobalMap {
			v.Define(gtID, k, val)
		}
		v.Define(gtID, v.Atoms.Intern("globalThis"), vm.ObjValue(gtID))
		s.SetGlobal("globalThis", vm.ObjValue(gtID))
		if sym := v.GetGlobal("Symbol"); sym.Kind == vm.KindObj {
			nd := v.Heap.OwnNative(sym.Obj())
			nd.Fn = nil
			nd.Host = func(m *vm.Vm, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
				desc := ""
				if len(args) > 0 && args[0].Kind != vm.KindUndef {
					s, err := m.ToString(args[0])
					if err != nil {
						return vm.UndefValue(), err
					}
					desc = s
				}
				return vm.SymValue(uint32(m.Atoms.NewSymbol(desc))), nil
			}
			v.Heap.Get(sym.Obj()).Flags &^= vm.FlagNotCallback
			v.Method(sym.Obj(), "for", 1, func(m *vm.Vm, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
				key, err := m.ToString(vm.Arg(args, 0))
				if err != nil {
					return vm.UndefValue(), err
				}
				return vm.SymValue(uint32(m.Atoms.SymbolFor(key))), nil
			})
			v.Method(sym.Obj(), "keyFor", 1, func(m *vm.Vm, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
				arg := vm.Arg(args, 0)
				if arg.Kind != vm.KindSym {
					return vm.UndefValue(), m.ThrowTypeError("Symbol.keyFor requires a Symbol argument.")
				}
				if key, ok := m.Atoms.KeyForSymbol(vm.Atom(arg.Sym())); ok {
					return m.StrVal(key), nil
				}
				return vm.UndefValue(), nil
			})
		}
		// Standard ES2015+ Array.prototype.slice is generic over array-like
		// receivers including TypedArrays (used by protobuf-es-lite / starpc).
		// Use v.Method (HostFn) instead of RegisterNative("slice", ...) so it
		// does not shadow built-in "slice" natives during RestoreSnapshot.
		origSlice := v.GetObj(v.Realm.ArrayProto, v.Atoms.Intern("slice"))
		if origSlice.Kind == vm.KindObj {
			v.Method(v.Realm.ArrayProto, "slice", 2, func(m *vm.Vm, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
				if this.Kind == vm.KindObj {
					if bv := m.Heap.Get(this.Obj()).Bytes(); bv != nil && bv.Elem != vm.BytesElemArrayBuffer && bv.Elem != vm.BytesElemDataView {
						n := bv.Len
						start, end := 0, n
						if len(args) > 0 && args[0].Kind != vm.KindUndef {
							sv, err := m.ToNumber(args[0])
							if err != nil {
								return vm.UndefValue(), err
							}
							if si := int(sv); si < 0 {
								start = max(n+si, 0)
							} else {
								start = min(si, n)
							}
						}
						if len(args) > 1 && args[1].Kind != vm.KindUndef {
							ev, err := m.ToNumber(args[1])
							if err != nil {
								return vm.UndefValue(), err
							}
							if ei := int(ev); ei < 0 {
								end = max(n+ei, 0)
							} else {
								end = min(ei, n)
							}
						}
						if end <= start {
							return m.NewArray(nil), nil
						}
						items := make([]vm.Value, end-start)
						for i := start; i < end; i++ {
							val, err := m.Get(this.Obj(), m.Atoms.Intern(strconv.Itoa(i)))
							if err != nil {
								return vm.UndefValue(), err
							}
							items[i-start] = val
						}
						return m.NewArray(items), nil
					}
				}
				res := m.Call(origSlice, this, args)
				if res.IsErr {
					return vm.UndefValue(), m.Throw(res.Err)
				}
				return res.Value, nil
			})
		}
		// Install ES6 Proxy constructor with get-trap support.
		proxyCtor := s.RegisterNative("Proxy", func(m *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
			if len(args) < 2 || args[0].Kind != vm.KindObj || args[1].Kind != vm.KindObj {
				return vm.ErrRes(m.TypeError("Cannot create proxy with a non-object as target or handler."))
			}
			obj := vm.NewObj(vm.NoID, vm.ObjProxy)
			obj.Payload = &vm.ProxyData{Target: args[0].Obj(), Handler: args[1].Obj()}
			return vm.Ok(vm.ObjValue(m.Alloc(obj)))
		})
		v.Heap.Get(proxyCtor.Obj()).Flags |= vm.FlagConstructor
		s.SetGlobal("Proxy", proxyCtor)
		v.Define(gtID, v.Atoms.Intern("Proxy"), proxyCtor)

		// Install ES6 Reflect namespace (ownKeys, get, set, has, deleteProperty,
		// apply, getPrototypeOf).
		reflectKey := func(m *vm.Vm, val vm.Value) (vm.Atom, error) {
			if val.Kind == vm.KindSym {
				return vm.Atom(val.Sym()), nil
			}
			s, err := m.ToString(val)
			if err != nil {
				return 0, err
			}
			return m.Atoms.Intern(s), nil
		}
		reflectID := v.NewObject()
		v.Method(reflectID, "ownKeys", 1, func(m *vm.Vm, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
			target := vm.Arg(args, 0)
			if target.Kind != vm.KindObj {
				return vm.UndefValue(), m.ThrowTypeError("Reflect.ownKeys called on non-object.")
			}
			keys := m.OwnPropertyKeys(target.Obj())
			out := make([]vm.Value, 0, len(keys))
			for _, k := range keys {
				if m.Atoms.IsSymbol(k) {
					out = append(out, vm.SymValue(uint32(k)))
				} else {
					out = append(out, m.StrVal(m.Atoms.Text(k)))
				}
			}
			return m.NewArray(out), nil
		})
		v.Method(reflectID, "get", 2, func(m *vm.Vm, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
			target := vm.Arg(args, 0)
			if target.Kind != vm.KindObj {
				return vm.UndefValue(), m.ThrowTypeError("Reflect.get called on non-object.")
			}
			key, err := reflectKey(m, vm.Arg(args, 1))
			if err != nil {
				return vm.UndefValue(), err
			}
			return m.Get(target.Obj(), key)
		})
		v.Method(reflectID, "set", 3, func(m *vm.Vm, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
			target := vm.Arg(args, 0)
			if target.Kind != vm.KindObj {
				return vm.UndefValue(), m.ThrowTypeError("Reflect.set called on non-object.")
			}
			key, err := reflectKey(m, vm.Arg(args, 1))
			if err != nil {
				return vm.UndefValue(), err
			}
			if err := m.SetProp(target.Obj(), key, vm.Arg(args, 2)); err != nil {
				return vm.BoolValue(false), nil
			}
			return vm.BoolValue(true), nil
		})
		v.Method(reflectID, "has", 2, func(m *vm.Vm, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
			target := vm.Arg(args, 0)
			if target.Kind != vm.KindObj {
				return vm.UndefValue(), m.ThrowTypeError("Reflect.has called on non-object.")
			}
			key, err := reflectKey(m, vm.Arg(args, 1))
			if err != nil {
				return vm.UndefValue(), err
			}
			return vm.BoolValue(m.HasProperty(target.Obj(), key)), nil
		})
		v.Method(reflectID, "deleteProperty", 2, func(m *vm.Vm, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
			target := vm.Arg(args, 0)
			if target.Kind != vm.KindObj {
				return vm.UndefValue(), m.ThrowTypeError("Reflect.deleteProperty called on non-object.")
			}
			key, err := reflectKey(m, vm.Arg(args, 1))
			if err != nil {
				return vm.UndefValue(), err
			}
			if err := m.DeleteProp(target.Obj(), key); err != nil {
				return vm.BoolValue(false), nil
			}
			return vm.BoolValue(true), nil
		})
		v.Method(reflectID, "apply", 3, func(m *vm.Vm, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
			fn := vm.Arg(args, 0)
			thisArg := vm.Arg(args, 1)
			argList := vm.Arg(args, 2)
			var callArgs []vm.Value
			if argList.Kind == vm.KindObj {
				n := len(m.Heap.Get(argList.Obj()).Items)
				callArgs = make([]vm.Value, n)
				copy(callArgs, m.Heap.Get(argList.Obj()).Items)
			}
			res := m.Call(fn, thisArg, callArgs)
			if res.IsErr {
				return vm.UndefValue(), m.Throw(res.Err)
			}
			return res.Value, nil
		})
		v.Method(reflectID, "getPrototypeOf", 1, func(m *vm.Vm, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
			target := vm.Arg(args, 0)
			if target.Kind != vm.KindObj {
				return vm.UndefValue(), m.ThrowTypeError("Reflect.getPrototypeOf called on non-object.")
			}
			p := m.Heap.Get(target.Obj()).Proto
			if p == vm.NoID {
				return vm.NullValue(), nil
			}
			return vm.ObjValue(p), nil
		})
		s.SetGlobal("Reflect", vm.ObjValue(reflectID))
		v.Define(gtID, v.Atoms.Intern("Reflect"), vm.ObjValue(reflectID))
	}
	if cfg.AllowDynamicFunction {
		makeDynCtor := func(name string, isAsync bool) vm.Value {
			prefix := "return (function("
			if isAsync {
				prefix = "return (async function("
			}
			fn := s.RegisterNative(name, func(m *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
				var params []string
				body := ""
				if len(args) > 0 {
					for i := 0; i < len(args)-1; i++ {
						p, err := m.ToString(args[i])
						if err != nil {
							return vm.ErrRes(m.ErrorValue(err))
						}
						params = append(params, p)
					}
					b, err := m.ToString(args[len(args)-1])
					if err != nil {
						return vm.ErrRes(m.ErrorValue(err))
					}
					body = b
				}
				src := prefix + strings.Join(params, ", ") + ") {\n" + body + "\n});"
				atoms := compiler.NewStrings()
				cprog, cerr := compiler.CompileModule(src, false, atoms)
				if cerr != nil {
					return vm.ErrRes(m.SyntaxError(cerr.Message))
				}
				entryProto, err := AppendProgram(m, cprog, atoms)
				if err != nil {
					return vm.ErrRes(m.Error(err.Error()))
				}
				obj := vm.NewObj(m.Realm.FunctionProto, vm.ObjClosure)
				obj.SetClosure(&vm.ClosureData{Proto: entryProto, Home: vm.NoID})
				return m.Call(vm.ObjValue(m.Alloc(obj)), vm.UndefValue(), nil)
			})
			v.Heap.Get(fn.Obj()).Flags |= vm.FlagConstructor
			return fn
		}
		fnCtor := makeDynCtor("Function", false)
		asyncFnCtor := makeDynCtor("AsyncFunction", true)
		v.Define(fnCtor.Obj(), v.Atoms.Intern("prototype"), vm.ObjValue(v.Realm.FunctionProto))
		v.Define(v.Realm.FunctionProto, v.Atoms.Intern("constructor"), fnCtor)
		v.Define(asyncFnCtor.Obj(), v.Atoms.Intern("prototype"), vm.ObjValue(v.Realm.AsyncFunctionProto))
		v.Define(v.Realm.AsyncFunctionProto, v.Atoms.Intern("constructor"), asyncFnCtor)
		s.SetGlobal("Function", fnCtor)
		if v.GlobalObj != vm.NoID {
			v.Define(v.GlobalObj, v.Atoms.Intern("Function"), fnCtor)
		}
	}
	return s
}

// roots passes the collector the session's top-level variables and each
// promise an async native has not settled yet.
func (s *Session) roots(visit func(vm.Value)) {
	for _, val := range s.vars {
		visit(val)
	}
	for p := range s.pendingAsync {
		visit(vm.ObjValue(p))
	}
	for _, rec := range s.esmModules {
		visit(vm.ObjValue(rec.exports))
		if rec.promise.Kind != vm.KindUndef {
			visit(rec.promise)
		}
	}
}

// Interrupt aborts any currently executing JavaScript loop or host call on s.
// Safe to call concurrently from any goroutine.
func (s *Session) Interrupt() {
	s.vm.Interrupt()
}

// RegisterNative registers a named synchronous native function on the session
// (and records it in the snapshot rebinding registry) returning its vm.Value.
func (s *Session) RegisterNative(name string, fn func(*vm.Vm, vm.Value, []vm.Value) vm.Res) vm.Value {
	// Wrap the native so it ignores the callee id, and register it by name for
	// later lookup.
	wrapped := func(vmInst *vm.Vm, this vm.Value, args []vm.Value, _ vm.Id) vm.Res {
		return fn(vmInst, this, args)
	}
	if s.natives != nil {
		s.natives[name] = wrapped
	}
	obj := vm.NewObj(s.vm.Realm.FunctionProto, vm.ObjNative)
	obj.SetNative(&vm.NativeData{Name: name, Fn: wrapped})
	return vm.ObjValue(s.vm.Alloc(obj))
}

// NewAsyncRawFunc creates an asynchronous native host function returning a JS
// Promise. start runs on the VM goroutine and returns a blocking work closure
// that executes on its own Go goroutine; work returns a settle closure executed
// back on the VM goroutine to resolve or reject the Promise.
func (s *Session) NewAsyncRawFunc(
	name string,
	start func(ctx context.Context, v *vm.Vm, this vm.Value, args []vm.Value) func() func(*vm.Vm) (vm.Value, vm.Value, bool),
) vm.Value {
	return s.RegisterNative(name, func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		// Run the starter under the active context, then settle the promise from a
		// goroutine.
		ctx := s.activeCtx
		if ctx == nil {
			ctx = context.Background()
		}
		work := start(ctx, vmInst, this, args)
		pid := vmInst.NewPromise()
		s.pendingAsync[pid] = struct{}{}
		go func() {
			settle := work()
			s.settleCh <- asyncSettlement{promiseID: pid, settle: settle}
		}()
		return vm.Ok(vm.ObjValue(pid))
	})
}

// NewAsyncFunc creates an asynchronous native host function whose Go callback
// receives converted Go arguments and returns a Go value or error.
func (s *Session) NewAsyncFunc(name string, fn func(ctx context.Context, args []any) (any, error)) vm.Value {
	return s.NewAsyncRawFunc(name, func(ctx context.Context, v *vm.Vm, _ vm.Value, args []vm.Value) func() func(*vm.Vm) (vm.Value, vm.Value, bool) {
		goArgs := make([]any, len(args))
		for i, a := range args {
			goArgs[i] = vmToGo(v, a, 0)
		}
		return func() func(*vm.Vm) (vm.Value, vm.Value, bool) {
			res, err := fn(ctx, goArgs)
			return func(v2 *vm.Vm) (vm.Value, vm.Value, bool) {
				if err != nil {
					return vm.UndefValue(), v2.Failure(v2.Realm.ErrorProto, err.Error(), vm.DiagnosticExecutionFailure), true
				}
				return GoToVM(v2, res), vm.UndefValue(), false
			}
		}
	})
}

// EvalModule compiles and invokes source immediately inside the active VM
// without wrapping it in REPL scaffolding. Safe to call re-entrantly from a
// native host function (such as __eval_cell_module during rlm.act).
func (s *Session) EvalModule(source string) (vm.Value, error) {
	// Compile the module source, reporting syntax errors as JSError.
	atoms := compiler.NewStrings()
	cprog, cerr := compiler.Compile(source, false, atoms)
	if cerr != nil {
		return vm.UndefValue(), &JSError{Name: "SyntaxError", Message: cerr.Message}
	}

	// Append the compiled program to the VM.
	entryProto, err := AppendProgram(s.vm, cprog, atoms)
	if err != nil {
		return vm.UndefValue(), err
	}

	// Run the entry closure and convert a thrown error. A fatal stop (timeout,
	// heap or step cap) throws no error object; report its message.
	obj := vm.NewObj(s.vm.Realm.FunctionProto, vm.ObjClosure)
	obj.SetClosure(&vm.ClosureData{Proto: entryProto, Home: vm.NoID})
	fn := vm.ObjValue(s.vm.Alloc(obj))
	res := s.vm.Call(fn, vm.UndefValue(), nil)
	if res.IsErr {
		if f := s.vm.Fatal; f != nil {
			return vm.UndefValue(), &JSError{Message: f.Message}
		}
		return vm.UndefValue(), s.extractJSError(res.Err)
	}
	return s.adoptEntry(res.Value), nil
}

// adoptEntry returns a promise that adopts what the module's entry promise
// settles to. The entry fulfills raw with the module's completion value, as
// psychoscript's does, so a completion that is a promise would reach a program
// awaiting the entry as the promise itself.
func (s *Session) adoptEntry(val vm.Value) vm.Value {
	// Anything but the entry's promise passes through, as does a rejection.
	v := s.vm
	if val.Kind != vm.KindObj || v.Heap.Get(val.Obj()).Promise() == nil {
		return val
	}
	pd := v.Heap.Get(val.Obj()).Promise()
	if pd.Status == vm.PromiseRejected {
		return val
	}

	// Resolve a new promise with the completion, now or once it is known.
	d := v.NewPromise()
	if pd.Status == vm.PromiseFulfilled {
		v.ResolveWith(d, pd.Value)
		return vm.ObjValue(d)
	}
	same := v.NativeFunction("", 1, func(_ *vm.Vm, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
		return vm.Arg(args, 0), nil
	}, vm.UndefValue())
	v.PerformThen(val.Obj(), vm.Reaction{Kind: vm.ReactionThen, OnFul: same, Derived: d})
	return vm.ObjValue(d)
}

// EvalProgram compiles and runs source as a standard JavaScript program, not
// as a REPL line: it is not wrapped, so top-level declarations stay local to
// the program, a trailing expression is not rewritten into the result, and
// source that is not a valid program is a SyntaxError. It returns the
// program's completion value once microtasks and async host promises settle.
func (s *Session) EvalProgram(source string) (vm.Value, error) {
	return s.ExecuteProgram(context.Background(), source)
}

// EvalRawContext is ExecuteProgram.
//
// Deprecated: use ExecuteProgram.
func (s *Session) EvalRawContext(ctx context.Context, source string) (vm.Value, error) {
	return s.ExecuteProgram(ctx, source)
}

// ExecuteProgram is EvalProgram under ctx: it drives microtasks and
// concurrent async host promises until settlement and honors ctx cancellation,
// interrupting both in-flight host calls and pure-JS CPU loops.
func (s *Session) ExecuteProgram(ctx context.Context, source string) (vm.Value, error) {
	// Install the context's interrupt watcher while the module runs.
	if ctx == nil {
		ctx = context.Background()
	}
	s.vm.ClearInterrupt()
	s.vm.StartRun()
	prevCtx := s.activeCtx
	s.activeCtx = ctx

	// Interrupt the VM when ctx ends before the run does.
	var done chan struct{}
	var watcherDone chan struct{}
	if ctx.Done() != nil {
		done = make(chan struct{})
		watcherDone = make(chan struct{})
		go func() {
			defer close(watcherDone)
			select {
			case <-ctx.Done():
				s.vm.Interrupt()
			case <-done:
			}
		}()
	}
	defer func() {
		if done != nil {
			close(done)
			<-watcherDone
		}
		s.activeCtx = prevCtx
		s.vm.ClearInterrupt()
	}()

	// Evaluate the module and drive its result promise to completion. Each
	// value kept across a call into the VM is a promise RunJobsUntil roots,
	// so the run may collect.
	var val vm.Value
	var err error
	s.vm.HostSafe(func() {
		if val, err = s.EvalModule(source); err == nil {
			val, err = s.drivePromise(ctx, val)
		}
	})
	if err != nil {
		return vm.UndefValue(), err
	}
	return val, nil
}

// EvalContext is the context-aware equivalent of Eval for persistent REPL turns.
func (s *Session) EvalContext(ctx context.Context, source string) (vm.Value, error) {
	// Default the context and ignore empty source.
	if ctx == nil {
		ctx = context.Background()
	}
	trimmed := strings.TrimSpace(source)
	if trimmed == "" {
		return vm.UndefValue(), nil
	}

	// Wrap the source for the REPL, falling back to statement form when the
	// expression form fails to compile.
	declared := compiler.TopLevelNames(trimmed)
	wrapped, isExpr := wrapREPLSource(trimmed, declared)
	atoms := compiler.NewStrings()
	cprog, cerr := compiler.Compile(wrapped, false, atoms)
	if cerr != nil && isExpr {
		wrapped = wrapREPLStatements(trimmed, declared)
		atoms = compiler.NewStrings()
		cprog, cerr = compiler.Compile(wrapped, false, atoms)
	}
	if cerr != nil {
		return vm.UndefValue(), &JSError{Name: "SyntaxError", Message: cerr.Message}
	}

	// Install the context's interrupt watcher while the program runs.
	s.vm.ClearInterrupt()
	s.vm.StartRun()
	prevCtx := s.activeCtx
	s.activeCtx = ctx

	// Interrupt the VM when ctx ends before the run does.
	var done chan struct{}
	var watcherDone chan struct{}
	if ctx.Done() != nil {
		done = make(chan struct{})
		watcherDone = make(chan struct{})
		go func() {
			defer close(watcherDone)
			select {
			case <-ctx.Done():
				s.vm.Interrupt()
			case <-done:
			}
		}()
	}
	defer func() {
		if done != nil {
			close(done)
			<-watcherDone
		}
		s.activeCtx = prevCtx
		s.vm.ClearInterrupt()
	}()

	// Append and call the compiled program, converting a thrown error, then
	// drive its result promise to completion. The entry's result is the only
	// value kept across a call into the VM, and RunJobsUntil roots it, so
	// the run may collect.
	entryProto, err := AppendProgram(s.vm, cprog, atoms)
	if err != nil {
		return vm.UndefValue(), err
	}
	var val vm.Value
	s.vm.HostSafe(func() { val, err = s.runEntry(ctx, entryProto) })
	if err != nil {
		return vm.UndefValue(), err
	}

	// Copy declared names out of the captured scope into globals and return the
	// captured result.
	if len(declared) > 0 && val.Kind == vm.KindObj {
		captureObj := s.vm.Heap.Get(val.Obj())
		if captureObj.Kind == vm.ObjOrdinary {
			for _, name := range declared {
				if p, ok := captureObj.Props.Get(s.vm.Atoms.Intern(name)); ok {
					s.SetGlobal(name, p.Value)
				}
			}
			if p, ok := captureObj.Props.Get(s.vm.Atoms.Intern("__repl_result")); ok {
				return p.Value, nil
			}
			return vm.UndefValue(), nil
		}
	}
	return val, nil
}

// runEntry calls the compiled REPL entry and drives its result promise.
// A fatal stop throws no error object, so its message is reported instead.
func (s *Session) runEntry(ctx context.Context, entryProto *vm.FuncProto) (vm.Value, error) {
	// Call the entry closure, converting a thrown error.
	obj := vm.NewObj(s.vm.Realm.FunctionProto, vm.ObjClosure)
	obj.SetClosure(&vm.ClosureData{Proto: entryProto, Home: vm.NoID})
	res := s.vm.Call(vm.ObjValue(s.vm.Alloc(obj)), vm.UndefValue(), nil)
	if res.IsErr {
		if f := s.vm.Fatal; f != nil {
			return vm.UndefValue(), &JSError{Message: f.Message}
		}
		return vm.UndefValue(), s.extractJSError(res.Err)
	}
	return s.drivePromise(ctx, res.Value)
}

// drivePromise settles val, running queued jobs and host settlements only
// while it is pending: jobs queued past its settlement stay queued, as
// psychoscript's driver leaves them once the program has its outcome.
func (s *Session) drivePromise(ctx context.Context, val vm.Value) (vm.Value, error) {
	if err := s.vm.RunJobsUntil(val); err != nil {
		return vm.UndefValue(), err
	}
	for val.Kind == vm.KindObj && s.vm.Heap.Get(val.Obj()).Promise() != nil {
		pd := s.vm.Heap.Get(val.Obj()).Promise()
		switch pd.Status {
		case vm.PromiseFulfilled:
			val = pd.Value
			continue
		case vm.PromiseRejected:
			return vm.UndefValue(), s.extractJSError(pd.Value)
		case vm.PromisePending:
			if len(s.pendingAsync) == 0 {
				return val, nil
			}
			// Wait for a settlement or the run's wait deadline, past which
			// the run has failed with TimeoutExceeded.
			item, ok, err := waitHost(ctx, s.vm, s.settleCh)
			if err != nil {
				s.vm.Interrupt()
				return vm.UndefValue(), err
			}
			if !ok {
				return vm.UndefValue(), &JSError{Message: s.vm.Fatal.Message}
			}
			s.applySettlement(item)
			// Drain any other settlements already ready before running jobs.
			for draining := true; draining; {
				select {
				case extra := <-s.settleCh:
					s.applySettlement(extra)
				default:
					draining = false
				}
			}
			if err := s.vm.RunJobsUntil(val); err != nil {
				return vm.UndefValue(), err
			}
		}
	}
	return val, nil
}

// settle is the Settle of a crossing in the session: it runs jobs and host
// settlements while promise p is pending.
func (s *Session) settle(p vm.Id) error {
	_, err := s.drivePromise(context.Background(), vm.ObjValue(p))
	return err
}

// applySettlement settles a host call's promise with what its settle closure
// gives. The closure is the embedder's and may call into the VM while it
// keeps values in Go locals, so it runs inside HostUnsafe.
func (s *Session) applySettlement(item asyncSettlement) {
	// Take the promise off the pending set and run the embedder's closure.
	delete(s.pendingAsync, item.promiseID)
	var val, errVal vm.Value
	var isErr bool
	s.vm.HostUnsafe(func() { val, errVal, isErr = item.settle(s.vm) })
	if isErr {
		s.vm.RejectPromise(item.promiseID, errVal)
	} else {
		s.vm.ResolvePromise(item.promiseID, val)
	}
}

func (s *Session) extractJSError(errVal vm.Value) error {
	// Fill the error from the thrown value's failure data and its name, message
	// and stack properties.
	je := &JSError{Value: errVal}
	if errVal.Kind == vm.KindObj {
		obj := s.vm.Heap.Get(errVal.Obj())
		if obj.Failure() != nil {
			je.Message = obj.Failure().Message
		}
		if np, ok := obj.Props.Get(s.vm.Names.Name); ok && np.Value.Kind == vm.KindStr {
			je.Name = s.vm.Text(np.Value.Str())
		}
		if mp, ok := obj.Props.Get(s.vm.Names.Message); ok && mp.Value.Kind == vm.KindStr {
			je.Message = s.vm.Text(mp.Value.Str())
		}
		if sv, ok := s.vm.FixedStack(errVal.Obj()); ok && sv.Kind == vm.KindStr {
			je.Stack = s.vm.Text(sv.Str())
		}
		if je.Name == "" && je.Message != "" {
			je.Name = "Error"
		}
		if je.Message == "" && je.Name == "" {
			je.Message = FormatValue(s.vm, errVal)
		}
		return je
	}
	if errVal.Kind == vm.KindStr {
		je.Message = s.vm.Text(errVal.Str())
		return je
	}
	je.Message = FormatValue(s.vm, errVal)
	return je
}

// GoToVM converts a standard Go value (nil, bool, numbers, string, []byte,
// []any, map[string]any) into a vm.Value.
func GoToVM(v *vm.Vm, raw any) vm.Value {
	switch x := raw.(type) {
	case nil:
		return vm.NullValue()
	case vm.Value:
		return x
	case bool:
		return vm.BoolValue(x)
	case int:
		return vm.NumValue(float64(x))
	case int32:
		return vm.NumValue(float64(x))
	case int64:
		return vm.NumValue(float64(x))
	case uint:
		return vm.NumValue(float64(x))
	case uint32:
		return vm.NumValue(float64(x))
	case uint64:
		return vm.NumValue(float64(x))
	case float32:
		return vm.NumValue(float64(x))
	case float64:
		return vm.NumValue(x)
	case string:
		return v.StrVal(x)
	case []byte:
		storeID := v.NewStorage(append([]byte(nil), x...))
		id := v.Alloc(vm.Obj{
			Proto:   v.Realm.BytesProtos[0],
			Kind:    vm.ObjBytes,
			Payload: &vm.BytesView{Store: storeID, Start: 0, Len: len(x), Elem: 0},
		})
		return vm.ObjValue(id)
	case []string:
		items := make([]vm.Value, len(x))
		for i, el := range x {
			items[i] = v.StrVal(el)
		}
		return v.NewArray(items)
	case []any:
		items := make([]vm.Value, len(x))
		for i, el := range x {
			items[i] = GoToVM(v, el)
		}
		return v.NewArray(items)
	case map[string]any:
		id := v.NewObject()
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			v.Define(id, v.Atoms.Intern(k), GoToVM(v, x[k]))
		}
		return vm.ObjValue(id)
	default:
		return v.StrVal(fmt.Sprint(x))
	}
}

// VMToGo converts a vm.Value into a standard Go value (nil, bool, float64,
// string, []byte, []any, map[string]any).
func VMToGo(v *vm.Vm, val vm.Value) any {
	return vmToGoWithBytes(v, val, 0)
}

func vmToGoWithBytes(v *vm.Vm, val vm.Value, depth int) any {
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
		if obj.Kind == vm.ObjBytes && obj.Bytes() != nil && obj.Bytes().Store != vm.NoID {
			buf := v.Heap.Get(obj.Bytes().Store).Storage()
			end := obj.Bytes().Start + obj.Bytes().Len
			if end > len(buf) {
				end = len(buf)
			}
			if obj.Bytes().Start >= 0 && obj.Bytes().Start <= end {
				out := make([]byte, end-obj.Bytes().Start)
				copy(out, buf[obj.Bytes().Start:end])
				return out
			}
		}
		if obj.Kind == vm.ObjArray {
			out := make([]any, len(obj.Items))
			for i, el := range obj.Items {
				out[i] = vmToGoWithBytes(v, el, depth+1)
			}
			return out
		}
		m := make(map[string]any, len(obj.Props.List))
		for _, p := range obj.Props.List {
			if p.Flags&vm.PropDefault != 0 {
				m[v.Atoms.Text(p.Key)] = vmToGoWithBytes(v, p.Value, depth+1)
			}
		}
		return m
	default:
		return nil
	}
}
