package host

import (
	"fmt"
	"strings"
	"sync/atomic"
)

// place is where a value made from the host sits: its path among the
// globals (nil inside a result), whether it is installed there, and the
// global whose snapshot hooks save the functions in it.
type place struct {
	global    []HostString
	installed bool
	owner     string
}

// child is the place of the value under key.
func (p place) child(key string) place {
	if p.global == nil {
		return p
	}
	path := make([]HostString, len(p.global), len(p.global)+1)
	copy(path, p.global)
	return place{global: append(path, NewHostString(key)), installed: p.installed, owner: p.owner}
}

// target is where a host function is, and how its calls are named and saved.
type target struct {
	label string
	path  []HostString
	owner string
}

// makeFunction makes the program function standing for a host callee,
// recording it in RunHost.Functions.
func makeFunction(vm *VM, c Callee, label string, pl place) Value {
	// Register the callee in the function table and pick the function's name.
	h := vm.Host
	index := len(h.Functions)
	h.Functions = append(h.Functions, FnEntry{
		Callee: c, Label: label, Path: pl.global, Owner: pl.owner,
		Installed: pl.installed, Reclaimable: !pl.installed,
	})
	name, ok := c.Name()
	if !ok {
		name = label
		if i := strings.LastIndexByte(label, '.'); i >= 0 {
			name = label[i+1:]
		}
	}

	// Create the native function bound to the table index.
	id := vm.NewNative(name, c.Length(), hostNative)
	o := vm.GetObj(id)
	o.Native.Data = []Value{NumValue(float64(index))}
	if c.Kind == CalleeFn && c.Fn != nil && c.Fn.Constructible {
		o.Native.Ctor = true
	}
	return ObjValue(id)
}

// hostNative is the native body of every function made from the host: it
// calls the callee its first data slot indexes in RunHost.Functions.
func hostNative(vm *VM, this Value, args []Value) (Value, error) {
	// Find the host function bound to the running native, throwing when its binding is lost.
	o := vm.GetObj(vm.CurrentCallee)
	if o == nil || o.Native == nil || len(o.Native.Data) == 0 {
		return UndefValue(), throwValue(typeError(vm, "A host function lost its binding."))
	}
	index := int(o.Native.Data[0].Num)
	if index < 0 || index >= len(vm.Host.Functions) {
		return UndefValue(), throwValue(typeError(vm, "A host function lost its binding."))
	}
	e := vm.Host.Functions[index]
	return callHost(vm, e.Callee, this, args, target{label: e.Label, path: e.Path, owner: e.Owner})
}

// LostFunction is a function a run lost on resume: calling it throws.
func LostFunction(name string) *HostFunction {
	shown := name
	if shown == "" {
		shown = "(anonymous)"
	}
	return &HostFunction{
		Name: name, OwnName: true,
		Lost: "The function " + shown + " came from the host and was lost when the run was suspended; get it again after resuming.",
	}
}

// SnapshotNatives are the natives a snapshot names, by name.
func SnapshotNatives() []SnapshotNative {
	return []SnapshotNative{
		{Name: "require_native", Fn: requireNative},
		{Name: "import_native", Fn: importNative},
		{Name: "host_native", Fn: hostNative},
		{Name: "promise_like_method", Fn: promiseLikeMethod},
	}
}

// panicResult is the failure of a host body that panicked.
func panicResult(label string, r any) HostResult {
	return HostErr(DiagHostError, fmt.Sprintf("The host function %s failed: %v", label, r))
}

// runBody calls a host body, turning a panic into a host failure.
func runBody(label string, body func() HostResult) (r HostResult) {
	defer func() {
		if p := recover(); p != nil {
			r = panicResult(label, p)
		}
	}()
	return body()
}

// callHost calls a host callee from the program. Its arguments cross to the
// host now. An async or durable function's call is queued to start at the
// next Launch and the program gets its promise; a failure crossing rejects
// it. A synchronous one is called now: its value crosses back at once, and
// work it left pending is a promise.
func callHost(vm *VM, c Callee, this Value, args []Value, t target) (Value, error) {
	// Handle callees that cannot cross the boundary: reclaimed and local ones.
	h := vm.Host
	switch c.Kind {
	case CalleeReclaimed:
		return UndefValue(), throwValue(typeError(vm, LostFunction(t.label).Lost))
	case CalleeLocal:
		if h.CallLocal == nil {
			return UndefValue(), throwValue(typeError(vm, t.label+" is not available in this runtime."))
		}
		return h.CallLocal(vm, c, this, args)
	}

	// Throw a lost function's message, or run its native body directly.
	if c.Kind == CalleeFn && c.Fn != nil {
		if c.Fn.Lost != "" {
			e := typeError(vm, c.Fn.Lost)
			locateAt(vm, e, callSite(vm))
			return UndefValue(), throwValue(e)
		}
		if c.Fn.Native != nil {
			return c.Fn.Native(vm, args)
		}
	}

	// Convert the arguments for the host, throwing or rejecting when one cannot cross.
	concurrent := c.Kind == CalleeDurable || (c.Fn != nil && c.Fn.IsAsync())
	takes := c.Kind == CalleeFn && c.Fn != nil && c.Fn.TakesFunctions
	site := callSite(vm)
	crossed, err := toHostArgs(vm, args, t.label, takes)
	if err != nil {
		e := thrownOf(err)
		locateAt(vm, e, site)
		if concurrent && vm.Fatal == nil {
			p := vm.NewPromise()
			reject(vm, p, e)
			return ObjValue(p), nil
		}
		return UndefValue(), throwValue(e)
	}

	// Start a concurrent call and return its promise.
	if concurrent {
		p := vm.NewPromise()
		r := Restart{
			Promise: p, Call: h.takeCall(), Label: t.label, Path: t.path,
			Args: crossed, Owner: t.owner, Site: site, Start: Start{Kind: StartCall},
		}
		cc := c
		h.queued = append(h.queued, queued{promise: p, callee: &cc, restart: r, holds: takes})
		return ObjValue(p), nil
	}

	// Run a synchronous call to completion; work it leaves pending becomes a promise.
	if c.Fn == nil || c.Fn.Sync == nil {
		return UndefValue(), throwValue(typeError(vm, t.label+" is not a function"))
	}
	id := h.takeCall()
	call := h.newCall(id, site, nil)
	body := c.Fn.Sync
	result := runBody(t.label, func() HostResult { return body(crossed, call) })
	h.NextEpoch()
	if result.Pending != nil {
		// Work left pending is a promise of its outcome.
		p := vm.NewPromise()
		settleHost(vm, p, &Settled{Result: Held{result: result}, Label: t.label, Owner: t.owner, Site: site})
		return ObjValue(p), nil
	}
	return syncResult(vm, c.Fn.Thenable, result, t, site)
}

// syncResult is what a synchronous call returns, or throws.
func syncResult(vm *VM, thenable bool, r HostResult, t target, site *CallSite) (Value, error) {
	// Settle the call from the host result.
	switch {
	case r.Err != nil:
		e := failureValue(vm, failedFromDiagnostic(r.Err))
		if id, ok := e.AsObj(); ok && site != nil {
			vm.LocateHostFailure(id, site.Offset(), site.Source(), NoID)
		}
		return UndefValue(), throwValue(e)
	case r.Thrown != nil && r.Thrown.Kind == HostInterrupt:
		return UndefValue(), interrupted(vm)
	case r.Thrown != nil:
		return UndefValue(), throwValue(thrownValue(vm, *r.Thrown, t.label, site, NoID))
	}
	v, err := resultFromHost(vm, r.Value, t.label, t.owner)
	if err != nil {
		e := thrownOf(err)
		locateAt(vm, e, site)
		return UndefValue(), throwValue(e)
	}
	if thenable {
		v = promiseLike(vm, v)
	}
	return v, nil
}

// trackWork runs host work on its own goroutine, settling p with what it
// ends with; flight records the call as in flight until then.
func trackWork(vm *VM, p ID, work func() Settlement, flight *InFlight) {
	h := vm.Host
	if flight != nil {
		h.Calls = append(h.Calls, *flight)
	}
	h.begin()
	go func() {
		s := func() (s Settlement) {
			defer func() {
				if r := recover(); r != nil {
					s = SettlementFailure(failedFromDiagnostic(panicResult(flight.Label, r).Err))
				}
			}()
			return work()
		}()
		h.finish(p, s)
	}()
}

// Launch starts the calls queued since the last Launch.
func Launch(vm *VM) {
	// Take the queued calls and start them.
	h := vm.Host
	if len(h.queued) == 0 {
		return
	}
	list := h.queued
	h.queued = nil
	for _, q := range list {
		if q.callee != nil {
			spawnCall(vm, q.promise, *q.callee, q.restart, q.holds)
		} else {
			trackWork(vm, q.promise, q.work, q.flight)
		}
	}
}

// RestartCall starts a restored call in flight again: an idempotent one runs
// again with its key, a started durable one waits on its data. A function no
// longer at its path fails the call.
func RestartCall(vm *VM, r Restart) {
	var (
		c  Callee
		ok bool
	)
	if r.Path != nil {
		c, ok = vm.Host.Resolve(r.Path)
	}
	if !ok {
		message := r.Label + " is not available in this runtime."
		vm.Host.post(r.Promise, SettlementFailure(FailedFromParts(DiagUncaught, NewHostString(message), nil)))
		return
	}
	spawnCall(vm, r.Promise, c, r, false)
}

// spawnCall starts an async or durable call on its own goroutine.
func spawnCall(vm *VM, p ID, c Callee, r Restart, holds bool) {
	// Create the call record and the in flight entry that a suspend sees.
	h := vm.Host
	call := h.newCall(r.Call, r.Site, r.Raw)
	detached := &atomic.Bool{}
	flight := &InFlight{
		Promise: p, Call: r.Call, Label: r.Label, Path: r.Path, Args: r.Args,
		Owner: r.Owner, Site: r.Site, Raw: r.Raw, HoldsFunctions: holds, Detached: detached,
	}
	label, owner, site, args := r.Label, r.Owner, r.Site, r.Args
	switch {
	case c.Kind == CalleeDurable && c.Durable != nil:
		d := c.Durable
		data := &DurableData{}
		dcall := &DurableCall{Call: call, Args: args}
		flight.Kind = CallKind{Kind: CallDurable, Data: data, Durable: d, Call: dcall}
		if r.Start.Kind == StartWait && r.Start.Data != nil {
			data.Set(r.Start.Data)
		}
		trackWork(vm, p, func() Settlement {
			// Start the durable work unless it already holds data from before a suspend.
			if data.Get() == nil {
				if d.Start == nil {
					return SettlementUndefined()
				}
				started := awaitResult(runBody(label, func() HostResult { return d.Start(args, call) }))
				if started.Err != nil || started.Thrown != nil || d.Wait == nil {
					return SettlementHost(started, label, owner, site)
				}
				v := started.Value
				data.Set(&v)
			}
			current := data.Get()
			if current == nil {
				// Cancelled before it could wait.
				return SettlementInterrupted()
			}
			waited := awaitResult(runBody(label, func() HostResult { return d.Wait(*current, dcall) }))
			data.Take()
			return SettlementHost(waited, label, owner, site)
		}, flight)
	case c.Kind == CalleeFn && c.Fn != nil && c.Fn.Async != nil:
		f := c.Fn
		kind := CallBlocking
		if f.Idempotent {
			kind = CallIdempotent
		}
		flight.Kind = CallKind{Kind: kind}
		trackWork(vm, p, func() Settlement {
			return SettlementHost(awaitResult(runBody(label, func() HostResult { return f.Async(args, call) })), label, owner, site)
		}, flight)
	case c.Kind == CalleeFn && c.Fn != nil && c.Fn.Sync != nil:
		// A restored call of a synchronous function runs on its own too.
		f := c.Fn
		flight.Kind = CallKind{Kind: CallIdempotent}
		trackWork(vm, p, func() Settlement {
			return SettlementHost(awaitResult(runBody(label, func() HostResult { return f.Sync(args, call) })), label, owner, site)
		}, flight)
	default:
		message := label + " is not available in this runtime."
		h.post(p, SettlementFailure(FailedFromParts(DiagUncaught, NewHostString(message), nil)))
	}
}

// ---------------------------------------------------------------------------
// Namespaces

// CallNamespace calls the function the namespace reference id names, which
// the program reached as callee: the namespace's Resolve gives the function,
// or the failure the call throws.
func CallNamespace(vm *VM, id ID, args []Value, callee Value) (Value, error) {
	// Find the namespace behind the reference, throwing when it is not one.
	h := vm.Host
	ns, ok := h.nsRefs[id]
	if !ok {
		return UndefValue(), throwValue(typeError(vm, vm.FormatValue(callee)+" is not a function"))
	}
	hn, ok := h.hostNamespaces[ns.root]
	if !ok || hn.ns == nil || hn.ns.Resolve == nil {
		return UndefValue(), throwValue(typeError(vm, "The namespace "+vm.Atoms.AtomStr(ns.root)+" is not available."))
	}
	resolved := hn.ns.Resolve(ns.keys)
	var c Callee
	switch {
	case resolved.Function != nil:
		c = FnCallee(resolved.Function)
	case resolved.Durable != nil:
		c = DurableCallee(resolved.Durable)
	default:
		f := resolved.Missing
		if f == nil {
			f = FailedFromParts(DiagUncaught, NewHostString(nsLabel(vm, ns)+" is not a function."), nil)
		}
		e := failureValue(vm, f)
		if eid, ok := e.AsObj(); ok {
			if s, ok := vm.CallLocation(); ok {
				vm.LocateHostFailure(eid, s.Offset(), s.Source(), NoID)
			}
		}
		return UndefValue(), throwValue(e)
	}

	// Where the function is among the globals, which only a call that may
	// start again on resume needs.
	var path []HostString
	if c.Kind == CalleeDurable || c.Fn.Idempotent {
		path = append(append([]HostString(nil), hn.global...), ns.keys...)
	}
	return callHost(vm, c, UndefValue(), args, target{label: nsLabel(vm, ns), path: path})
}

// NamespaceKeys lists the names directly under the namespace reference id.
func NamespaceKeys(vm *VM, id ID) ([]HostString, error) {
	// Find the namespace and its host root, throwing when either is missing.
	// Find the namespace and its host root, throwing when either is missing.
	h := vm.Host
	ns, ok := h.nsRefs[id]
	if !ok {
		return nil, throwValue(typeError(vm, "Not a namespace reference."))
	}
	hn, ok := h.hostNamespaces[ns.root]
	if !ok || hn.ns == nil {
		return nil, throwValue(typeError(vm, "The namespace "+vm.Atoms.AtomStr(ns.root)+" is not available."))
	}
	if hn.ns.Keys == nil {
		return nil, nil
	}

	// List the keys with the host; a value it throws is converted and rethrown.
	keys, thrown := hn.ns.Keys(ns.keys)
	if thrown != nil {
		v, err := fromHost(vm, thrown, nsLabel(vm, ns), place{}, 0)
		if err != nil {
			return nil, err
		}
		return nil, throwValue(v)
	}
	return keys, nil
}

// NamespaceChild returns the namespace reference for key under id.
func NamespaceChild(vm *VM, id ID, key string) (Value, bool) {
	ns, ok := vm.Host.nsRefs[id]
	if !ok {
		return UndefValue(), false
	}
	keys := append(append([]HostString(nil), ns.keys...), NewHostString(key))
	return nsRef(vm, nsPath{root: ns.root, keys: keys}), true
}

// IsNamespaceRef reports whether id is a namespace reference.
func IsNamespaceRef(vm *VM, id ID) bool {
	_, ok := vm.Host.nsRefs[id]
	return ok
}

// nsLabel names a namespace path: "api.issues.list".
func nsLabel(vm *VM, ns nsPath) string {
	var b strings.Builder
	b.WriteString(vm.Atoms.AtomStr(ns.root))
	for _, k := range ns.keys {
		b.WriteByte('.')
		b.WriteString(k.String())
	}
	return b.String()
}

// nsRef makes a namespace reference object for ns.
func nsRef(vm *VM, ns nsPath) Value {
	// Allocate a namespace reference object and index it by id.
	h := vm.Host
	o := NewObj(KindNamespace, NoID)
	o.Namespace = &NamespaceData{Path: nsLabel(vm, ns)}
	id := vm.Alloc(o)
	if h.nsRefs == nil {
		h.nsRefs = make(map[ID]nsPath)
	}
	h.nsRefs[id] = ns
	return ObjValue(id)
}

// ---------------------------------------------------------------------------
// Sync-thenable results

// promiseLike gives an ordinary object result the prototype whose then,
// catch and finally act on a settled copy.
func promiseLike(vm *VM, v Value) Value {
	// Only a plain object with the default prototype becomes promise-like.
	id, ok := v.AsObj()
	if !ok {
		return v
	}
	o := vm.GetObj(id)
	if o == nil || o.Kind != KindOrdinary || o.Proto != vm.Realm.ObjectProto {
		return v
	}
	o.Proto = promiseLikeProto(vm)
	return v
}

// promiseLikeProto returns the prototype of sync-thenable results, made once.
func promiseLikeProto(vm *VM) ID {
	// Return the prototype of promise-like results, creating it once.
	h := vm.Host
	if h.hasPromiseLike {
		return h.promiseLike
	}
	id := vm.Alloc(NewObj(KindOrdinary, vm.Realm.ObjectProto))
	for _, m := range []struct {
		name   string
		length uint32
	}{{"then", 2}, {"catch", 1}, {"finally", 1}} {
		f := vm.NewNative(m.name, m.length, promiseLikeMethod)
		vm.GetObj(f).Native.Data = []Value{vm.NewString(m.name)}
		vm.DefineProp(id, vm.Atoms.Intern(m.name), ObjValue(f), PropHidden)
	}
	h.promiseLike, h.hasPromiseLike = id, true
	return id
}

// promiseLikeMethod is then, catch or finally of a sync-thenable result: it
// acts on a promise fulfilled with a copy of the result's own fields.
func promiseLikeMethod(vm *VM, this Value, args []Value) (Value, error) {
	// Copy the source's enumerable own data properties into a fresh settled promise.
	// Reject calls on a receiver that is not an object.
	source, ok := this.AsObj()
	if !ok {
		return UndefValue(), throwValue(typeError(vm, "Method called on a non-object"))
	}

	// Copy the source's enumerable own data properties into a fresh object.
	copyID := vm.NewObject()
	if so := vm.GetObj(source); so != nil {
		for _, p := range so.Props {
			if p.Flags&PropAccessor == 0 && p.Flags&PropEnumerable != 0 {
				vm.DefineProp(copyID, p.Key, p.Value, PropDefault)
			}
		}
	}

	// Settle a promise with the copy.
	p := vm.NewPromise()
	vm.settle(p, PromiseFulfilled, ObjValue(copyID))

	// Find which method is called from the data bound to the running native.
	name := ""
	if o := vm.GetObj(vm.CurrentCallee); o != nil && o.Native != nil && len(o.Native.Data) > 0 {
		name = vm.Text(o.Native.Data[0])
	}

	// Subscribe the handler that the called method installs.
	derived := vm.NewPromise()
	first, second := argAt(args, 0), argAt(args, 1)
	switch name {
	case "then":
		vm.Subscribe(p, Reaction{Kind: ReactionThen, OnFulfilled: first, OnRejected: second, Derived: derived})
	case "catch":
		vm.Subscribe(p, Reaction{Kind: ReactionThen, OnRejected: first, Derived: derived})
	case "finally":
		vm.Subscribe(p, Reaction{Kind: ReactionCallback, Derived: derived, Callback: func(vm *VM, s PromiseState, v Value) error {
			if vm.IsCallable(first) {
				if _, err := vm.Call(first, UndefValue(), nil); err != nil {
					return vm.rejectWith(derived, err)
				}
			}
			if s == PromiseRejected {
				return vm.RejectPromise(derived, v)
			}
			return vm.ResolvePromise(derived, v)
		}})
	default:
		return UndefValue(), nil
	}
	return ObjValue(derived), nil
}

// ---------------------------------------------------------------------------
// Modules

// coreModules are Node's core modules, fixed so every host gives the same
// answer.
var coreModules = map[string]bool{
	"assert": true, "async_hooks": true, "buffer": true, "child_process": true, "cluster": true,
	"console": true, "constants": true, "crypto": true, "dgram": true, "diagnostics_channel": true,
	"dns": true, "domain": true, "events": true, "fs": true, "http": true, "http2": true, "https": true,
	"inspector": true, "module": true, "net": true, "os": true, "path": true, "perf_hooks": true,
	"process": true, "punycode": true, "querystring": true, "readline": true, "repl": true,
	"stream": true, "string_decoder": true, "sys": true, "timers": true, "tls": true,
	"trace_events": true, "tty": true, "url": true, "util": true, "v8": true, "vm": true,
	"wasi": true, "worker_threads": true, "zlib": true,
}

// moduleName is a specifier without its "node:" prefix.
func moduleName(specifier string) string { return strings.TrimPrefix(specifier, "node:") }

// isRuntimeModule reports whether a specifier names a module a runtime
// provides, rather than a package.
func isRuntimeModule(specifier string) bool {
	if strings.HasPrefix(specifier, "node:") || specifier == "bun" || strings.HasPrefix(specifier, "bun:") {
		return true
	}
	if rest, ok := strings.CutPrefix(specifier, "std:"); ok && rest != "" {
		return true
	}
	first, _, _ := strings.Cut(specifier, "/")
	return coreModules[first]
}

// cannotImport says why specifier can't be loaded.
func cannotImport(specifier string) string {
	if strings.HasPrefix(specifier, ".") || strings.HasPrefix(specifier, "/") || strings.HasPrefix(specifier, "file:") {
		return fmt.Sprintf("Cannot import %q: local files can't be imported.", specifier)
	}
	if isRuntimeModule(specifier) {
		return fmt.Sprintf("Cannot import %q: this runtime doesn't provide it.", specifier)
	}
	return fmt.Sprintf("Cannot import %q: packages can't be installed here.", specifier)
}

// globalValue returns the global named name, defining it from the host
// globals first if needed; undefined counts as none.
func globalValue(vm *VM, name string) (Value, bool) {
	// Define the host global on first use, then read it.
	a := vm.Atoms.Intern(name)
	if _, ok := vm.Globals[a]; !ok {
		DefineHostGlobal(vm, name)
	}
	v, ok := vm.Globals[a]
	if !ok || v.Kind == ValUndef {
		return UndefValue(), false
	}
	return v, true
}

// module is a module, as require returns it and a default import binds it:
// a global, by its Node module name.
func module(vm *VM, specifier string) (Value, error) {
	// Return the module from its cache when it was loaded before.
	// Return the cached module when it was loaded before.
	h := vm.Host
	name := moduleName(specifier)
	if v, ok := h.modulesLoaded[name]; ok {
		return v, nil
	}

	// Find the module as a global, through the module name table, or by alias; fail when none matches.
	found, ok := globalValue(vm, name)
	if !ok {
		if global, named := h.Modules[name]; named {
			found, ok = globalValue(vm, global)
		}
	}
	if !ok {
		var err error
		found, ok, err = alias(vm, name)
		if err != nil {
			return UndefValue(), err
		}
	}
	if !ok {
		return UndefValue(), throwValue(makeFailure(vm, vm.Realm.ErrorProto, cannotImport(specifier), DiagUncaught))
	}

	// Cache the module.
	if h.modulesLoaded == nil {
		h.modulesLoaded = make(map[string]Value)
	}
	h.modulesLoaded[name] = found
	return found, nil
}

// alias returns the globals that provide Node's other names for them.
func alias(vm *VM, name string) (Value, bool, error) {
	switch name {
	case "fs/promises":
		fs, ok := globalValue(vm, "fs")
		id, isObj := fs.AsObj()
		if !ok || !isObj {
			return UndefValue(), false, nil
		}
		v, err := vm.Get(id, vm.Atoms.Intern("promises"))
		if err != nil {
			return UndefValue(), false, err
		}
		return v, v.Kind != ValUndef, nil
	case "url":
		return pick(vm, "URL", "URLSearchParams")
	case "util":
		return pick(vm, "TextEncoder", "TextDecoder")
	case "buffer":
		return pick(vm, "Buffer", "atob", "btoa")
	}
	return UndefValue(), false, nil
}

// pick gathers the named globals that exist into an object.
func pick(vm *VM, names ...string) (Value, bool, error) {
	id := NoID
	for _, n := range names {
		v, ok := globalValue(vm, n)
		if !ok {
			continue
		}
		if id == NoID {
			id = vm.Alloc(NewObj(KindOrdinary, NoID))
		}
		vm.DefineProp(id, vm.Atoms.Intern(n), v, PropDefault)
	}
	if id == NoID {
		return UndefValue(), false, nil
	}
	return ObjValue(id), true, nil
}

// namespace is what import * and import() see: the module's own properties,
// and the module itself as default.
func namespace(vm *VM, specifier string) (Value, error) {
	// Load the module the namespace is built from.
	// Load the module the namespace is built from.
	m, err := module(vm, specifier)
	if err != nil {
		return UndefValue(), err
	}

	// Return the cached namespace when one exists.
	h := vm.Host
	name := moduleName(specifier)
	if v, ok := h.namespaces[name]; ok {
		return v, nil
	}

	// Build the namespace object from the module's enumerable properties, reading accessors, and add the default export.
	id := vm.Alloc(NewObj(KindOrdinary, NoID))
	if mid, ok := m.AsObj(); ok {
		if mo := vm.GetObj(mid); mo != nil {
			for _, p := range append([]PropEntry(nil), mo.Props...) {
				if p.Flags&PropEnumerable == 0 {
					continue
				}
				v := p.Value
				if p.Flags&PropAccessor != 0 {
					if v, err = vm.Get(mid, p.Key); err != nil {
						return UndefValue(), err
					}
				}
				vm.DefineProp(id, p.Key, v, PropDefault)
			}
		}
	}
	vm.DefineProp(id, vm.Atoms.Intern("default"), m, PropDefault)

	// Cache the namespace.
	if h.namespaces == nil {
		h.namespaces = make(map[string]Value)
	}
	h.namespaces[name] = ObjValue(id)
	return ObjValue(id), nil
}

// requireNative is require(name).
func requireNative(vm *VM, _ Value, args []Value) (Value, error) {
	if len(args) == 0 || args[0].Kind != ValStr {
		return UndefValue(), throwValue(typeError(vm, "require expects a module name string."))
	}
	return module(vm, vm.Text(args[0]))
}

// Import kinds of the compiler's import hook.
const (
	// ImportDefault imports the default export.
	ImportDefault = iota
	// ImportNamespace imports the namespace object.
	ImportNamespace
	// ImportNamed imports a named export.
	ImportNamed
	// ImportEffect imports for side effects only.
	ImportEffect
	// ImportDynamic is a dynamic import expression.
	ImportDynamic
)

// importNative is the compiler's import hook: %import(specifier, kind, name).
func importNative(vm *VM, _ Value, args []Value) (Value, error) {
	// Read the specifier and the import kind from the arguments.
	// Read the specifier, falling back to its string form.
	specifier := ""
	if len(args) > 0 {
		if args[0].Kind == ValStr {
			specifier = vm.Text(args[0])
		} else {
			specifier = vm.FormatValue(args[0])
		}
	}

	// Read the import kind, defaulting to the default import.
	kind := ImportDefault
	if len(args) > 1 && args[1].Kind == ValNum {
		kind = int(args[1].Num)
	}

	// Dispatch on the import kind.
	switch kind {
	case ImportDefault:
		return module(vm, specifier)
	case ImportNamespace:
		return namespace(vm, specifier)
	case ImportNamed:
		ns, err := namespace(vm, specifier)
		if err != nil {
			return UndefValue(), err
		}
		if len(args) < 3 || args[2].Kind != ValStr {
			return UndefValue(), nil
		}
		name := vm.Text(args[2])
		id, _ := ns.AsObj()
		p, ok := vm.GetObj(id).Own(vm.Atoms.Intern(name))
		if !ok {
			return UndefValue(), throwValue(syntaxError(vm, fmt.Sprintf("%q has no export named %q.", specifier, name)))
		}
		return p.Value, nil
	case ImportEffect:
		_, err := module(vm, specifier)
		return UndefValue(), err
	}
	p := vm.NewPromise()
	ns, err := namespace(vm, specifier)
	if err != nil {
		var t *Thrown
		if !asThrown(err, &t) {
			return UndefValue(), err
		}
		locateAt(vm, t.Value, callSite(vm))
		reject(vm, p, t.Value)
	} else {
		vm.settle(p, PromiseFulfilled, ns)
	}
	return ObjValue(p), nil
}

// asThrown reports whether err is a JS exception.
func asThrown(err error, t **Thrown) bool {
	th, ok := err.(*Thrown)
	if ok {
		*t = th
	}
	return ok
}
