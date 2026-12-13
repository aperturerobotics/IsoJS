package snapshot

import (
	"encoding/binary"
	"fmt"
	"math"
)

// Extension is a composable unit of host capabilities installed once on a runtime
// and contributed to every run.
type Extension interface {
	// Globals returns host globals contributed for each run and on resume.
	Globals(run *Run) []GlobalBinding
	// Modules returns module specifier aliases mapped to global names, e.g. ("std:fs", "fs").
	Modules() [][2]string
	// BootModules returns precompiled modules installed once per runtime before user code runs.
	BootModules() []CompiledModule
	// ScopeID returns an optional canonical capability scope digest folded into snapshot hosts_id.
	ScopeID() (string, bool)
}

// BaseExtension provides default no-op implementations for Extension methods.
// Concrete extensions may embed BaseExtension and override only the hooks they need.
type BaseExtension struct{}

// Globals returns no host globals by default.
func (BaseExtension) Globals(*Run) []GlobalBinding { return nil }

// Modules returns no module aliases by default.
func (BaseExtension) Modules() [][2]string { return nil }

// BootModules returns no boot modules by default.
func (BaseExtension) BootModules() []CompiledModule { return nil }

// ScopeID reports no capability scope digest by default.
func (BaseExtension) ScopeID() (string, bool) { return "", false }

// BootImage holds the cached VM state produced by running a runtime's boot modules once.
// Each subsequent run clones from BootImage so boot module interpretation is paid only once.
type BootImage struct {
	Atoms         *Strings
	HeapObjs      []Obj
	HeapWeak      bool
	Cells         []Slot
	Realm         Realm
	Names         Names
	GlobalMap     map[Atom]Value
	CharStrs      []StrID
	Protos        []*FuncProto
	Consts        []Value
	Templates     []TemplateSite
	TemplateObjs  []*ID
	Globals       []Value
	GlobalNames   []Atom
	LoadedSources []*ModuleSource
	BigInts       BigIntIntern
	ArraysWalked  bool
	Digest        string
}

// FNV-1a 64-bit offset basis and prime constants.
const (
	fnvOffsetBasis uint64 = 0xcbf29ce484222325
	fnvPrime       uint64 = 0x00000100000001b3
)

func fnvBytes(h uint64, data []byte) uint64 {
	for _, b := range data {
		h ^= uint64(b)
		h *= fnvPrime
	}
	return h
}

func fnvUint64LE(h uint64, n uint64) uint64 {
	var buf [8]byte
	binary.LittleEndian.PutUint64(buf[:], n)
	return fnvBytes(h, buf[:])
}

// BootModulesDigest computes a deterministic 16-hex FNV-1a digest over the ordered
// list of boot modules for snapshot hosts_id folding and cache keys.
func BootModulesDigest(modules []CompiledModule) string {
	// Fold module count followed by each module's name, source code, bytecode hash, and TS flag.
	h := fnvUint64LE(fnvOffsetBasis, uint64(len(modules)))
	for i := range modules {
		m := &modules[i]
		h = fnvUint64LE(h, uint64(len(m.Name)))
		h = fnvBytes(h, []byte(m.Name))
		h = fnvUint64LE(h, uint64(len(m.Code)))
		h = fnvBytes(h, []byte(m.Code))
		h = fnvBytes(h, []byte(BytecodeHash(m.Program)))
		// Only TypeScript modules fold this marker so JavaScript-only digests stay unchanged.
		if m.TypeScript {
			h = fnvBytes(h, []byte("ts"))
		}
	}
	return fmt.Sprintf("%016x", h)
}

// BuildBootImage runs boot modules synchronously in a fresh VM and caches the resulting state.
func BuildBootImage(modules []CompiledModule) (*BootImage, *Diagnostic) {
	// Initialize a bare VM and disable incremental GC mid-boot so the cached heap is dense.
	vm := NewVM(BareRunHost(), Limits{}, FreshStrings())
	vm.GC.ObjLimit = math.MaxUint64
	vm.GC.CellLimit = math.MaxUint64

	// Load and execute each boot module in order, exporting own enumerable string properties.
	for i := range modules {
		m := &modules[i]
		loadBootModule(vm, m)
		var result Value
		if m.Execute != nil {
			var execErr error
			result, execErr = m.Execute(vm)
			if vm.Fatal != nil {
				fatal := vm.Fatal
				vm.Fatal = nil
				return nil, fatal
			}
			if execErr != nil {
				return nil, diagnoseError(execErr)
			}
		}
		if result.Kind == ValObj {
			if err := installExports(vm, ID(result.U32)); err != nil {
				return nil, err
			}
		}
	}

	// Reject boot modules that leave pending microtask jobs behind.
	if len(vm.Jobs) > 0 {
		return nil, &Diagnostic{
			Kind:    DiagnosticExecutionFailure,
			Message: "Boot module left pending microtask jobs.",
		}
	}

	// Flatten the heap and snapshot all VM tables into an immutable BootImage.
	heapObjs, err := vm.Heap.FlattenForBoot()
	if err != nil {
		return nil, &Diagnostic{
			Kind:    DiagnosticExecutionFailure,
			Message: err.Error(),
		}
	}
	var loadedSources []*ModuleSource
	if vm.LoadedCode != nil {
		loadedSources = append([]*ModuleSource(nil), vm.LoadedCode.Sources...)
	}
	globalMap := make(map[Atom]Value, len(vm.GlobalMap))
	for k, v := range vm.GlobalMap {
		globalMap[k] = v
	}
	return &BootImage{
		Atoms:         vm.Atoms.Clone(),
		HeapObjs:      heapObjs,
		HeapWeak:      vm.Heap.Weak,
		Cells:         append([]Slot(nil), vm.Cells...),
		Realm:         vm.Realm,
		Names:         vm.Names,
		GlobalMap:     globalMap,
		CharStrs:      append([]StrID(nil), vm.CharStrs...),
		Protos:        append([]*FuncProto(nil), vm.Protos...),
		Consts:        append([]Value(nil), vm.Consts...),
		Templates:     append([]TemplateSite(nil), vm.Templates...),
		TemplateObjs:  append([]*ID(nil), vm.TemplateObjs...),
		Globals:       append([]Value(nil), vm.Globals...),
		GlobalNames:   append([]Atom(nil), vm.GlobalNames...),
		LoadedSources: loadedSources,
		BigInts:       vm.BigInts.Clone(),
		ArraysWalked:  vm.ArraysWalked,
		Digest:        BootModulesDigest(modules),
	}, nil
}

// NewVM clones this BootImage into an independent VM ready to run user code.
func (img *BootImage) NewVM(host *RunHost, limits Limits) *VM {
	// Deep-clone mutable tables while sharing immutable prototypes and module sources.
	if host == nil {
		host = BareRunHost()
	}
	host.BootImage = img
	host.BootDigest = img.Digest
	globalMap := make(map[Atom]Value, len(img.GlobalMap))
	for k, v := range img.GlobalMap {
		globalMap[k] = v
	}

	// Assemble the cloned VM and capture its snapshot base.
	var loadedCode *LoadedCodeState
	if len(img.LoadedSources) > 0 {
		loadedCode = &LoadedCodeState{
			Sources: append([]*ModuleSource(nil), img.LoadedSources...),
		}
	}
	vm := &VM{
		Host:         host,
		Limits:       limits,
		Atoms:        img.Atoms.Clone(),
		Heap:         FromBootHeap(img.HeapObjs, img.HeapWeak),
		Cells:        append([]Slot(nil), img.Cells...),
		Realm:        img.Realm,
		Names:        img.Names,
		GlobalMap:    globalMap,
		CharStrs:     append([]StrID(nil), img.CharStrs...),
		Protos:       append([]*FuncProto(nil), img.Protos...),
		NativeProto:  &FuncProto{Meta: &ProtoMeta{Name: "<native>"}},
		Consts:       append([]Value(nil), img.Consts...),
		Templates:    append([]TemplateSite(nil), img.Templates...),
		TemplateObjs: append([]*ID(nil), img.TemplateObjs...),
		Globals:      append([]Value(nil), img.Globals...),
		GlobalNames:  append([]Atom(nil), img.GlobalNames...),
		LoadedCode:   loadedCode,
		BigInts:      img.BigInts.Clone(),
		ArraysWalked: img.ArraysWalked,
		NativeList:   defaultNatives(),
		RNG:          1,
	}
	vm.SnapshotBase = BaseOf(vm)
	return vm
}

func loadBootModule(vm *VM, m *CompiledModule) {
	// Record the loaded module source and append any compiled prototypes and constants.
	if vm.LoadedCode == nil {
		vm.LoadedCode = &LoadedCodeState{}
	}
	vm.LoadedCode.Sources = append(vm.LoadedCode.Sources, &ModuleSource{
		Name:       m.Name,
		Code:       m.Code,
		TypeScript: m.TypeScript,
	})
	if m.Program != nil {
		vm.Protos = append(vm.Protos, m.Program.Protos...)
		vm.Consts = append(vm.Consts, m.Program.Consts...)
	}
}

// installExports binds id's own enumerable string properties as globals and updates matching global slots.
func installExports(vm *VM, id ID) *Diagnostic {
	// Validate object ID before iterating over its own property keys.
	if int(id) >= len(vm.Heap.Objs) {
		return &Diagnostic{
			Kind:    DiagnosticExecutionFailure,
			Message: fmt.Sprintf("invalid export object id %d", id),
		}
	}
	obj := &vm.Heap.Objs[id]
	var exported map[Atom]Value
	for _, key := range obj.PropOrder {
		if key <= SymLast {
			continue
		}
		slot, ok := obj.Props[key]
		if !ok || !slot.Enumerable {
			continue
		}
		vm.GlobalMap[key] = slot.Value
		if len(vm.GlobalNames) > 0 {
			if exported == nil {
				exported = make(map[Atom]Value)
			}
			exported[key] = slot.Value
		}
	}

	// Update matching global slots in a single pass over the global names.
	if len(exported) == 0 {
		return nil
	}
	for i, name := range vm.GlobalNames {
		if i >= len(vm.Globals) {
			break
		}
		if val, ok := exported[name]; ok {
			vm.Globals[i] = val
		}
	}
	return nil
}

func diagnoseError(err error) *Diagnostic {
	if diag, ok := err.(*Diagnostic); ok {
		return diag
	}
	return &Diagnostic{
		Kind:    DiagnosticExecutionFailure,
		Message: err.Error(),
	}
}
