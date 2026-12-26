package engine

import (
	"fmt"
	"strings"

	"github.com/aperturerobotics/isojs/vm"
)

// modules.go ports psychoscript's module loader (host.rs module, alias,
// namespace, require_native and import_native): a module is a global, by its
// Node module name, and import * sees the module's own enumerable
// properties plus the module itself as default. Nothing is ever loaded from
// a file or package.

// importGlobal is the compiler's import hook global; the compiler emits a
// call to it for each import declaration and import() expression.
const importGlobal = "%import"

// Import kinds the compiler passes as the hook's second argument.
const (
	importDefault = iota
	importNamespace
	importNamed
	importBare
	importDynamic
)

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

// moduleLoader caches one VM's loaded modules and namespaces by module name,
// so every import of a module sees the same objects.
type moduleLoader struct {
	loaded     map[string]vm.Value
	namespaces map[string]vm.Value
}

// roots passes the collector every module and namespace l caches.
func (l *moduleLoader) roots(visit func(vm.Value)) {
	for _, val := range l.loaded {
		visit(val)
	}
	for _, val := range l.namespaces {
		visit(val)
	}
}

// installModules defines require, unless a global of that name exists, and
// the compiler's import hook, both bound to a new loader.
func installModules(v *vm.Vm) {
	if _, ok := v.GlobalMap[v.Atoms.Intern("require")]; !ok {
		req := v.NewNativeFunc("require", nil)
		v.Heap.OwnNative(req.Obj()).Length = 1
		v.Global("require", req)
	}
	v.Global(importGlobal, v.NewNativeFunc(importGlobal, nil))
	_ = rebindModules(v)
}

// rebindModules gives v a loader of its own and points require and the
// import hook at it. A VM cloned from the builtins template shares the
// template's natives, so without this every clone would share one cache,
// and one VM's require would hand another an id from its own heap. It returns
// the loader.
func rebindModules(v *vm.Vm) *moduleLoader {
	// Make the loader and register its caches as roots, then bind the
	// natives installModules defined.
	l := &moduleLoader{loaded: map[string]vm.Value{}, namespaces: map[string]vm.Value{}}
	v.AddRoots(l.roots)
	bind := func(name string, fn func(*vm.Vm, vm.Value, []vm.Value) vm.Res) {
		nd := v.Heap.OwnNative(v.GlobalMap[v.Atoms.Intern(name)].Obj())
		nd.Fn = func(m *vm.Vm, this vm.Value, args []vm.Value, _ vm.Id) vm.Res { return fn(m, this, args) }
	}
	if req := v.GetGlobal("require"); req.Kind == vm.KindObj && v.Heap.Get(req.Obj()).Native() != nil && v.Heap.Get(req.Obj()).Native().Name == "require" {
		bind("require", l.require)
	}
	bind(importGlobal, l.importHook)
	return l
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
		return fmt.Sprintf("Cannot import \"%s\": local files can't be imported.", specifier)
	}
	if isRuntimeModule(specifier) {
		return fmt.Sprintf("Cannot import \"%s\": this runtime doesn't provide it.", specifier)
	}
	return fmt.Sprintf("Cannot import \"%s\": packages can't be installed here.", specifier)
}

// globalValue returns the global named name; undefined counts as none.
func globalValue(v *vm.Vm, name string) (vm.Value, bool) {
	val, ok := v.LookupGlobal(v.Atoms.Intern(name))
	if !ok || val.Kind == vm.KindUndef {
		return vm.UndefValue(), false
	}
	return val, true
}

// module is a module as require returns it and a default import binds it: a
// global by its module name, or an alias, or a failure naming why it can't be
// imported.
func (l *moduleLoader) module(v *vm.Vm, specifier string) vm.Res {
	// Return the cached module when it was loaded before.
	name := moduleName(specifier)
	if val, ok := l.loaded[name]; ok {
		return vm.Ok(val)
	}

	// Find the module as a global or by alias; fail when neither matches.
	found, ok := globalValue(v, name)
	if !ok {
		r := alias(v, name)
		if r.IsErr {
			return r
		}
		found, ok = r.Value, r.Value.Kind != vm.KindUndef
	}
	if !ok {
		return vm.ErrRes(v.Error(cannotImport(specifier)))
	}
	l.loaded[name] = found
	return vm.Ok(found)
}

// alias returns the globals that provide Node's other names for them, or
// undefined.
func alias(v *vm.Vm, name string) vm.Res {
	switch name {
	case "fs/promises":
		fs, ok := globalValue(v, "fs")
		if !ok || fs.Kind != vm.KindObj {
			return vm.Ok(vm.UndefValue())
		}
		val, err := v.Get(fs.Obj(), v.Atoms.Intern("promises"))
		if err != nil {
			return vm.ErrRes(v.ErrorValue(err))
		}
		return vm.Ok(val)
	case "url":
		return vm.Ok(pick(v, "URL", "URLSearchParams"))
	case "util":
		return vm.Ok(pick(v, "TextEncoder", "TextDecoder"))
	case "buffer":
		return vm.Ok(pick(v, "Buffer", "atob", "btoa"))
	}
	return vm.Ok(vm.UndefValue())
}

// pick gathers the named globals that exist into an object, or gives
// undefined when none does.
func pick(v *vm.Vm, names ...string) vm.Value {
	id := vm.NoID
	for _, n := range names {
		val, ok := globalValue(v, n)
		if !ok {
			continue
		}
		if id == vm.NoID {
			id = v.Alloc(vm.NewObj(vm.NoID, vm.ObjOrdinary))
		}
		v.Define(id, v.Atoms.Intern(n), val)
	}
	if id == vm.NoID {
		return vm.UndefValue()
	}
	return vm.ObjValue(id)
}

// namespace is what import * and import() see: a null-prototype object of
// the module's own enumerable properties, with the module itself as default.
func (l *moduleLoader) namespace(v *vm.Vm, specifier string) vm.Res {
	// Load the module, then return its cached namespace when one exists.
	r := l.module(v, specifier)
	if r.IsErr {
		return r
	}
	m := r.Value
	name := moduleName(specifier)
	if ns, ok := l.namespaces[name]; ok {
		return vm.Ok(ns)
	}

	// Copy the module's enumerable own properties, reading accessors.
	id := v.Alloc(vm.NewObj(vm.NoID, vm.ObjOrdinary))
	if m.Kind == vm.KindObj {
		for _, k := range v.OwnKeys(m.Obj()) {
			val, err := v.Get(m.Obj(), k)
			if err != nil {
				return vm.ErrRes(v.ErrorValue(err))
			}
			v.Define(id, k, val)
		}
	}
	v.Define(id, v.Atoms.Intern("default"), m)
	ns := vm.ObjValue(id)
	l.namespaces[name] = ns
	return vm.Ok(ns)
}

// require is require(name).
func (l *moduleLoader) require(v *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
	if len(args) == 0 || args[0].Kind != vm.KindStr {
		return vm.ErrRes(v.TypeError("require expects a module name string."))
	}
	return l.module(v, v.Text(args[0].Str()))
}

// importHook is %import(specifier, kind, name).
func (l *moduleLoader) importHook(v *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
	// Read the specifier, converting a non-string, and the import kind.
	specifier := ""
	if len(args) > 0 {
		s, err := v.ToString(args[0])
		if err != nil {
			return vm.ErrRes(v.ErrorValue(err))
		}
		specifier = s
	}
	kind := importDefault
	if len(args) > 1 && args[1].Kind == vm.KindNum {
		kind = int(args[1].Num)
	}

	// Dispatch on the import kind.
	switch kind {
	case importDefault:
		return l.module(v, specifier)
	case importNamespace:
		return l.namespace(v, specifier)
	case importNamed:
		r := l.namespace(v, specifier)
		if r.IsErr || len(args) < 3 || args[2].Kind != vm.KindStr {
			if r.IsErr {
				return r
			}
			return vm.Ok(vm.UndefValue())
		}
		name := v.Text(args[2].Str())
		key := v.Atoms.Intern(name)
		if !v.HasOwn(r.Value.Obj(), key) {
			return vm.ErrRes(v.SyntaxError(fmt.Sprintf("\"%s\" has no export named \"%s\".", specifier, name)))
		}
		return vm.Ok(v.GetObj(r.Value.Obj(), key))
	case importBare:
		if r := l.module(v, specifier); r.IsErr {
			return r
		}
		return vm.Ok(vm.UndefValue())
	}

	// import() settles a promise with the namespace or the failure.
	p := v.NewPromise()
	if r := l.namespace(v, specifier); r.IsErr {
		v.RejectPromise(p, r.Err)
	} else {
		v.ResolvePromise(p, r.Value)
	}
	return vm.Ok(vm.ObjValue(p))
}
