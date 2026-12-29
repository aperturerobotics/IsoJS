package engine

import (
	"context"
	"path"
	"strconv"
	"strings"

	"github.com/aperturerobotics/isojs/compiler"
	"github.com/aperturerobotics/isojs/vm"
)

// Extended %import hook kinds emitted by compiler.CompileESModule.
const (
	importExportGetter = 5
	importReexport     = 6
	importReexportAll  = 7
	importExportValue  = 8
)

// ModuleSource describes a resolved ES module returned by a ModuleResolver.
// Either Source (JavaScript/TypeScript ES module code) or BuildNamespace
// (a host-constructed module namespace object) should be set.
type ModuleSource struct {
	// ID is the canonical resolved module identifier (e.g. "/dist/plugin.js"),
	// used as the module cache key, import.meta.url, and referrer for relative
	// imports inside this module.
	ID string
	// Source is the ES module source text.
	Source string
	// TypeScript reports that Source should be parsed as TypeScript.
	TypeScript bool
	// BuildNamespace, when non-nil, constructs a synthetic module namespace
	// object directly without compiling Source.
	BuildNamespace func(v *vm.Vm) (vm.Value, error)
}

// ModuleResolver resolves an ES module specifier imported from referrer
// (empty string for top-level ImportModule calls).
type ModuleResolver func(referrer, specifier string) (ModuleSource, error)

// isPathSpecifier reports whether specifier uses POSIX absolute or relative
// path syntax ("/", "./", or "../").
func isPathSpecifier(specifier string) bool {
	return strings.HasPrefix(specifier, "/") || strings.HasPrefix(specifier, "./") || strings.HasPrefix(specifier, "../")
}

// isCleanRelTail reports whether s is a non-empty clean relative path tail with
// no leading/trailing slash, no "//", and no "." or ".." segments.
func isCleanRelTail(s string) bool {
	// Reject empty, leading/trailing slash, or double-slash tails.
	if len(s) == 0 || s[0] == '/' || s[len(s)-1] == '/' {
		return false
	}
	segStart := 0
	for i := 0; i <= len(s); i++ {
		if i < len(s) && s[i] != '/' {
			continue
		}
		segLen := i - segStart
		if segLen == 0 {
			return false
		}
		if segLen == 1 && s[segStart] == '.' {
			return false
		}
		if segLen == 2 && s[segStart] == '.' && s[segStart+1] == '.' {
			return false
		}
		segStart = i + 1
	}
	return true
}

// isCleanAbsPath reports whether p is already a canonical POSIX absolute path.
func isCleanAbsPath(p string) bool {
	if len(p) == 0 || p[0] != '/' {
		return false
	}
	if len(p) == 1 {
		return true
	}
	return isCleanRelTail(p[1:])
}

// resolveCleanParts returns prefix and tail whose concatenation equals
// ResolvePathSpecifier(referrer, specifier) when referrer and specifier fit
// the clean "./" or "../" fast path.
func resolveCleanParts(referrer, specifier string) (prefix, tail string, ok bool) {
	if !isCleanAbsPath(referrer) {
		return "", "", false
	}
	if strings.HasPrefix(specifier, "./") {
		t := specifier[2:]
		if !isCleanRelTail(t) {
			return "", "", false
		}
		if slash := strings.LastIndexByte(referrer, '/'); slash >= 0 {
			return referrer[:slash+1], t, true
		}
		return "", "", false
	}
	if strings.HasPrefix(specifier, "../") {
		t := specifier[3:]
		if !isCleanRelTail(t) {
			return "", "", false
		}
		if slash := strings.LastIndexByte(referrer, '/'); slash > 0 {
			if parentSlash := strings.LastIndexByte(referrer[:slash], '/'); parentSlash >= 0 {
				return referrer[:parentSlash+1], t, true
			}
		}
	}
	return "", "", false
}

// ResolvePathSpecifier resolves a relative ("./", "../") or absolute ("/")
// module specifier against referrer using POSIX path rules, returning the
// cleaned path. Bare specifiers are returned unchanged.
func ResolvePathSpecifier(referrer, specifier string) string {
	// Return already-clean absolute paths directly without allocation.
	if strings.HasPrefix(specifier, "/") {
		if isCleanAbsPath(specifier) {
			return specifier
		}
		return path.Clean(specifier)
	}

	// Fast-path clean "./" and "../" imports from clean absolute referrers.
	if strings.HasPrefix(specifier, "./") || strings.HasPrefix(specifier, "../") {
		if prefix, tail, ok := resolveCleanParts(referrer, specifier); ok {
			return prefix + tail
		}
		base := "/"
		if referrer != "" {
			base = path.Dir(referrer)
		}
		return path.Join(base, specifier)
	}
	return specifier
}

// esmSpecKey identifies a bare module import by its referrer and specifier.
type esmSpecKey struct {
	// referrer is the importing module's canonical ID.
	referrer string
	// specifier is the raw bare import specifier.
	specifier string
}

type esmRecord struct {
	id      string
	exports vm.Id
	promise vm.Value // entry promise returned by the async module function
	// load is Session.esmLoads counting this module, or zero for a namespace
	// the host built.
	load uint64
}

// SetModuleResolver installs or replaces the session's ES module resolver.
func (s *Session) SetModuleResolver(resolver ModuleResolver) {
	s.moduleResolver = resolver
	clear(s.esmAliases)
	clear(s.esmResolved)
}

// ImportModule resolves, compiles, evaluates, and caches an ES module and its
// transitive dependencies under ctx, driving top-level await and microtasks to
// settlement, and returns the module's namespace object.
func (s *Session) ImportModule(ctx context.Context, specifier string) (vm.Value, error) {
	// Prepare the session and VM run state for the module import.
	if ctx == nil {
		ctx = context.Background()
	}
	s.vm.ClearInterrupt()
	s.startRun()
	prevCtx, loads := s.activeCtx, s.esmLoads
	s.activeCtx = ctx
	s.esmImportDepth++

	// Watch ctx cancellation so long compiles or module loops interrupt promptly.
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
		// Release cross-module compile tables once the outermost import finishes.
		s.esmImportDepth--
		if s.esmImportDepth == 0 && !s.compiling {
			s.compileAtoms = compiler.Strings{}
			s.compileAtomMap = nil
		}
		if done != nil {
			close(done)
			<-watcherDone
		}
		s.activeCtx = prevCtx
		s.vm.ClearInterrupt()
	}()

	// Load the entry module and drive top-level await to settlement.
	var nsVal vm.Value
	var err error
	s.vm.HostSafe(func() {
		rec, loadErr := s.loadESModule("", specifier)
		if loadErr != nil {
			err = loadErr
			return
		}
		if rec.promise.Kind == vm.KindObj && s.vm.Heap.Get(rec.promise.Obj()).Promise() != nil {
			if _, err = s.drivePromise(ctx, rec.promise); err != nil {
				return
			}
		}
		nsVal = vm.ObjValue(rec.exports)
	})
	if err != nil {
		return vm.UndefValue(), s.runError(ctx, loads, err)
	}
	return nsVal, nil
}

// loadESModule resolves specifier from referrer, returning the cached module
// record if already loaded (including in-progress circular imports), or
// compiling and starting evaluation of the module.
// recordESMAlias remembers a specifier-to-ID resolution so repeat imports of
// the same module skip redundant ModuleResolver source reads. Bare specifiers
// are always keyed per (referrer, specifier) even when id equals specifier.
func (s *Session) recordESMAlias(referrer, specifier, candidate, id string, isPath bool) {
	if isPath {
		if id != candidate {
			if s.esmAliases == nil {
				s.esmAliases = make(map[string]string)
			}
			s.esmAliases[candidate] = id
		}
		return
	}
	if s.esmResolved == nil {
		s.esmResolved = make(map[esmSpecKey]string)
	}
	s.esmResolved[esmSpecKey{referrer: referrer, specifier: specifier}] = id
}

func (s *Session) loadESModule(referrer, specifier string) (*esmRecord, error) {
	// Require a configured resolver before consulting cached module records.
	if s.moduleResolver == nil {
		return nil, &JSError{Name: "Error", Message: "Cannot import " + strconv.Quote(specifier) + ": no ES module resolver configured."}
	}

	// Check cached modules before invoking the host resolver to avoid redundant
	// source reads when shared modules are re-imported across the graph.
	isPath := isPathSpecifier(specifier)
	candidate := specifier
	if isPath {
		if prefix, tail, ok := resolveCleanParts(referrer, specifier); ok && len(prefix)+len(tail) <= 256 {
			var pathBuf [256]byte
			buf := append(pathBuf[:0], prefix...)
			buf = append(buf, tail...)
			if rec, hit := s.esmModules[string(buf)]; hit {
				return rec, nil
			}
			if aliasID, hit := s.esmAliases[string(buf)]; hit {
				if rec, ok := s.esmModules[aliasID]; ok {
					return rec, nil
				}
			}
		}
		candidate = ResolvePathSpecifier(referrer, specifier)
		if rec, ok := s.esmModules[candidate]; ok {
			return rec, nil
		}
		if aliasID, ok := s.esmAliases[candidate]; ok {
			if rec, ok := s.esmModules[aliasID]; ok {
				return rec, nil
			}
		}
	} else if aliasID, ok := s.esmResolved[esmSpecKey{referrer: referrer, specifier: specifier}]; ok {
		if rec, ok := s.esmModules[aliasID]; ok {
			return rec, nil
		}
	}

	// Resolve and load the module source from the configured ModuleResolver.
	src, err := s.moduleResolver(referrer, specifier)
	if err != nil {
		return nil, &JSError{Name: "Error", Message: "Cannot import " + strconv.Quote(specifier) + ": " + err.Error()}
	}
	id := src.ID
	if id == "" {
		id = candidate
	}
	if rec, ok := s.esmModules[id]; ok {
		s.recordESMAlias(referrer, specifier, candidate, id, isPath)
		return rec, nil
	}

	// Build synthetic host namespaces directly without compiling source.
	v := s.vm
	if src.BuildNamespace != nil {
		val, buildErr := src.BuildNamespace(v)
		if buildErr != nil {
			return nil, buildErr
		}
		var exportsID vm.Id
		if val.Kind == vm.KindObj {
			exportsID = val.Obj()
		} else {
			exportsID = v.Alloc(vm.NewObj(vm.NoID, vm.ObjOrdinary))
			v.Define(exportsID, v.Atoms.Intern("default"), val)
		}
		rec := &esmRecord{id: id, exports: exportsID, promise: vm.UndefValue()}
		if s.esmModules == nil {
			s.esmModules = make(map[string]*esmRecord)
		}
		s.esmModules[id] = rec
		s.recordESMAlias(referrer, specifier, candidate, id, isPath)
		return rec, nil
	}

	// Create and register the module namespace object BEFORE compiling/running
	// so circular imports immediately observe this module's namespace object.
	exportsID := v.Alloc(vm.NewObj(vm.NoID, vm.ObjOrdinary))
	s.esmLoads++
	rec := &esmRecord{id: id, exports: exportsID, promise: vm.UndefValue(), load: s.esmLoads}
	if s.esmModules == nil {
		s.esmModules = make(map[string]*esmRecord)
	}
	s.esmModules[id] = rec

	// Compile and append the module source into the session VM.
	entry, cerr, err := s.loadSource(s.runContext(), src.Source, compiler.Options{TypeScript: src.TypeScript, ESModule: true})
	if cerr != nil {
		delete(s.esmModules, id)
		return nil, &JSError{Name: "SyntaxError", Message: cerr.Message}
	}
	if err != nil {
		delete(s.esmModules, id)
		return nil, err
	}

	// Build import.meta = { url: id } and the per-module %import hook.
	urlVal := GoToVM(v, id)
	metaID := v.Alloc(vm.NewObj(vm.NoID, vm.ObjOrdinary))
	v.Define(metaID, v.Atoms.Intern("url"), urlVal)
	importFn := s.newModuleImportHook(urlVal)

	// Execute the module entry function with its exports, import hook, and meta.
	res := v.Call(entry, vm.UndefValue(), []vm.Value{
		vm.ObjValue(exportsID),
		importFn,
		vm.ObjValue(metaID),
	})
	if res.IsErr {
		delete(s.esmModules, id)
		if f := v.Fatal; f != nil {
			return nil, &JSError{Message: f.Message}
		}
		return nil, s.extractJSError(res.Err)
	}
	rec.promise = res.Value

	// If the async module entry already rejected synchronously, surface that error.
	if rec.promise.Kind == vm.KindObj {
		if pd := v.Heap.Get(rec.promise.Obj()).Promise(); pd != nil && pd.Status == vm.PromiseRejected {
			delete(s.esmModules, id)
			return nil, s.extractJSError(pd.Value)
		}
	}
	s.recordESMAlias(referrer, specifier, candidate, id, isPath)
	return rec, nil
}

// newModuleImportHook creates the per-module %import(arg0, kind, ...) native
// function carrying referrerVal in NativeData.Data and sharing one handler.
func (s *Session) newModuleImportHook(referrerVal vm.Value) vm.Value {
	if s.esmImportFn == nil {
		s.esmImportFn = s.moduleImportHook
	}
	return s.vm.NewNativeFuncWithData(importGlobal, referrerVal, s.esmImportFn)
}

// moduleImportHook handles %import(arg0, kind, ...) calls for ES modules,
// reading the importing module's canonical referrer ID from callee's Data.
func (s *Session) moduleImportHook(m *vm.Vm, _ vm.Value, args []vm.Value, callee vm.Id) vm.Res {
	// Dispatch export-registration and re-export helper calls first.
	kind := importDefault
	if len(args) > 1 && args[1].Kind == vm.KindNum {
		kind = int(args[1].Num)
	}
	switch kind {
	case importExportGetter:
		if len(args) < 4 || args[0].Kind != vm.KindObj || args[2].Kind != vm.KindStr {
			return vm.Ok(vm.UndefValue())
		}
		key := m.Atoms.Intern(m.Text(args[2].Str()))
		if err := m.DefineOwnProperty(args[0].Obj(), key, vm.Descriptor{
			HasGet:          true,
			Get:             args[3],
			HasEnumerable:   true,
			Enumerable:      true,
			HasConfigurable: true,
			Configurable:    true,
		}); err != nil {
			return vm.ErrRes(m.ErrorValue(err))
		}
		return vm.Ok(vm.UndefValue())

	case importExportValue:
		if len(args) < 4 || args[0].Kind != vm.KindObj || args[2].Kind != vm.KindStr {
			return vm.Ok(vm.UndefValue())
		}
		key := m.Atoms.Intern(m.Text(args[2].Str()))
		m.Define(args[0].Obj(), key, args[3])
		return vm.Ok(vm.UndefValue())

	case importReexport:
		if len(args) < 5 || args[0].Kind != vm.KindObj || args[2].Kind != vm.KindObj || args[3].Kind != vm.KindStr || args[4].Kind != vm.KindStr {
			return vm.Ok(vm.UndefValue())
		}
		exportsObj := args[0].Obj()
		depObj := args[2].Obj()
		exportedKey := m.Atoms.Intern(m.Text(args[3].Str()))
		importedKey := m.Atoms.Intern(m.Text(args[4].Str()))
		getter := m.NativeFunction("get "+m.Text(args[3].Str()), 0, func(vm2 *vm.Vm, _ vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
			return vm2.Get(depObj, importedKey)
		}, vm.UndefValue())
		if err := m.DefineOwnProperty(exportsObj, exportedKey, vm.Descriptor{
			HasGet:          true,
			Get:             getter,
			HasEnumerable:   true,
			Enumerable:      true,
			HasConfigurable: true,
			Configurable:    true,
		}); err != nil {
			return vm.ErrRes(m.ErrorValue(err))
		}
		return vm.Ok(vm.UndefValue())

	case importReexportAll:
		if len(args) < 3 || args[0].Kind != vm.KindObj || args[2].Kind != vm.KindObj {
			return vm.Ok(vm.UndefValue())
		}
		exportsObj := args[0].Obj()
		depObj := args[2].Obj()
		defaultAtom := m.Atoms.Intern("default")
		for _, k := range m.OwnKeys(depObj) {
			if k == defaultAtom || m.HasOwn(exportsObj, k) {
				continue
			}
			key := k
			getter := m.NativeFunction("get", 0, func(vm2 *vm.Vm, _ vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
				return vm2.Get(depObj, key)
			}, vm.UndefValue())
			if err := m.DefineOwnProperty(exportsObj, key, vm.Descriptor{
				HasGet:          true,
				Get:             getter,
				HasEnumerable:   true,
				Enumerable:      true,
				HasConfigurable: true,
				Configurable:    true,
			}); err != nil {
				return vm.ErrRes(m.ErrorValue(err))
			}
		}
		return vm.Ok(vm.UndefValue())
	}

	// Read the importing module referrer and convert the target specifier to string.
	referrer := ""
	if nd := m.Heap.Get(callee).Native(); nd != nil && nd.Data.Kind == vm.KindStr {
		referrer = m.Text(nd.Data.Str())
	}
	specifier := ""
	if len(args) > 0 {
		str, err := m.ToString(args[0])
		if err != nil {
			return vm.ErrRes(m.ErrorValue(err))
		}
		specifier = str
	}

	// Handle dynamic import() by returning a promise settled with the namespace.
	if kind == importDynamic {
		p := m.NewPromise()
		rec, err := s.loadESModule(referrer, specifier)
		if err != nil {
			m.RejectPromise(p, m.Error(err.Error()))
			return vm.Ok(vm.ObjValue(p))
		}
		ns := vm.ObjValue(rec.exports)
		if rec.promise.Kind == vm.KindObj {
			if pd := m.Heap.Get(rec.promise.Obj()).Promise(); pd != nil && pd.Status == vm.PromisePending {
				onFul := m.NativeFunction("", 1, func(_ *vm.Vm, _ vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
					return ns, nil
				}, vm.UndefValue())
				m.PerformThen(rec.promise.Obj(), vm.Reaction{Kind: vm.ReactionThen, OnFul: onFul, Derived: p})
				return vm.Ok(vm.ObjValue(p))
			}
		}
		m.ResolvePromise(p, ns)
		return vm.Ok(vm.ObjValue(p))
	}

	// Resolve the static import and project the requested export form.
	rec, err := s.loadESModule(referrer, specifier)
	if err != nil {
		return vm.ErrRes(m.Error(err.Error()))
	}
	ns := vm.ObjValue(rec.exports)
	switch kind {
	case importDefault:
		val, getErr := m.Get(rec.exports, m.Atoms.Intern("default"))
		if getErr != nil {
			return vm.ErrRes(m.ErrorValue(getErr))
		}
		return vm.Ok(val)
	case importNamespace:
		return vm.Ok(ns)
	case importNamed:
		if len(args) < 3 || args[2].Kind != vm.KindStr {
			return vm.Ok(vm.UndefValue())
		}
		name := m.Text(args[2].Str())
		val, getErr := m.Get(rec.exports, m.Atoms.Intern(name))
		if getErr != nil {
			return vm.ErrRes(m.ErrorValue(getErr))
		}
		return vm.Ok(val)
	case importBare:
		return vm.Ok(vm.UndefValue())
	}
	return vm.Ok(ns)
}
