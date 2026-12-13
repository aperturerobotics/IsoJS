package snapshot

import (
	"errors"
	"strings"
	"testing"
)

type sampleExt struct {
	BaseExtension
	scope string
}

func (e sampleExt) ScopeID() (string, bool) { return e.scope, e.scope != "" }

func TestExtensionInterfaceDefaults(t *testing.T) {
	// Verify BaseExtension satisfies Extension with empty defaults.
	var ext Extension = sampleExt{scope: "fs:read"}
	if got := ext.Globals(&Run{}); len(got) != 0 {
		t.Fatalf("expected no default globals, got %d", len(got))
	}
	if got := ext.Modules(); len(got) != 0 {
		t.Fatalf("expected no default modules, got %d", len(got))
	}
	if got := ext.BootModules(); len(got) != 0 {
		t.Fatalf("expected no default boot modules, got %d", len(got))
	}
	scope, ok := ext.ScopeID()
	if !ok || scope != "fs:read" {
		t.Fatalf("expected scope fs:read, got (%q, %v)", scope, ok)
	}
}

func TestBootModulesRunAndExportsBecomeGlobals(t *testing.T) {
	// Build a boot module that exports { a: 1, b: 'hi' } plus a non-enumerable and symbol prop.
	mod := CompiledModule{
		Name: "std.js",
		Code: "const hidden = 7; ({ a: 1, b: 'hi' });",
		Execute: func(vm *VM) (Value, error) {
			// Allocate an export object with enumerable, non-enumerable, and symbol properties.
			exportObj := NewObj(&vm.Realm.ObjectProto, KindPlain)
			atomA := vm.Atoms.Intern("a")
			atomB := vm.Atoms.Intern("b")
			atomHidden := vm.Atoms.Intern("hidden")
			strHi := vm.Atoms.AddString("hi", false, false)

			exportObj.SetProp(atomA, PropSlot{Value: NumValue(1), Enumerable: true})
			exportObj.SetProp(atomB, PropSlot{Value: StrValue(strHi), Enumerable: true})
			exportObj.SetProp(atomHidden, PropSlot{Value: NumValue(7), Enumerable: false})
			exportObj.SetProp(Atom(1), PropSlot{Value: NumValue(99), Enumerable: true}) // symbol key <= SymLast

			id := vm.Heap.Alloc(exportObj)
			return ObjValue(id), nil
		},
	}

	img, diag := BuildBootImage([]CompiledModule{mod})
	if diag != nil {
		t.Fatalf("unexpected boot diagnostic: %v", diag)
	}
	if len(img.Digest) != 16 {
		t.Fatalf("expected 16-hex digest, got %q", img.Digest)
	}
	if len(img.HeapObjs) == 0 {
		t.Fatal("expected non-empty boot heap")
	}

	// Verify enumerable string exports are bound as globals and hidden/symbol keys are not.
	atomA, ok := img.Atoms.Lookup("a")
	if !ok {
		t.Fatal("expected atom 'a'")
	}
	if v, exists := img.GlobalMap[atomA]; !exists || v.Kind != ValNum || v.Num != 1 {
		t.Fatalf("expected global a = 1, got (%v, %v)", v, exists)
	}
	atomB, ok := img.Atoms.Lookup("b")
	if !ok {
		t.Fatal("expected atom 'b'")
	}
	if v, exists := img.GlobalMap[atomB]; !exists || v.Kind != ValStr {
		t.Fatalf("expected global b to be string, got (%v, %v)", v, exists)
	}
	if atomHidden, ok := img.Atoms.Lookup("hidden"); ok {
		if _, exists := img.GlobalMap[atomHidden]; exists {
			t.Fatal("non-enumerable 'hidden' must not be exported")
		}
	}
	if _, exists := img.GlobalMap[Atom(1)]; exists {
		t.Fatal("symbol key must not be exported")
	}

	// Verify cached boot heap clones cleanly into independent VMs.
	one := img.NewVM(nil, Limits{})
	two := img.NewVM(nil, Limits{})
	if one.Heap.Len() != len(img.HeapObjs) || two.Heap.Len() != one.Heap.Len() {
		t.Fatalf("cloned heap lengths mismatch: one=%d two=%d img=%d", one.Heap.Len(), two.Heap.Len(), len(img.HeapObjs))
	}
	one.Heap.Alloc(NewObj(nil, KindPlain))
	if two.Heap.Len() == one.Heap.Len() {
		t.Fatal("mutating one cloned VM heap must not affect another")
	}
}

func TestBootModuleErrorIsDiagnostic(t *testing.T) {
	// Verify errors thrown during boot module execution surface as a Diagnostic.
	mod := CompiledModule{
		Name: "std.js",
		Code: "throw new RangeError('nope');",
		Execute: func(vm *VM) (Value, error) {
			return UndefValue(), errors.New("RangeError: nope")
		},
	}
	_, diag := BuildBootImage([]CompiledModule{mod})
	if diag == nil {
		t.Fatal("expected diagnostic from failing boot module")
	}
	if !strings.Contains(diag.Message, "nope") {
		t.Fatalf("expected diagnostic containing 'nope', got %q", diag.Message)
	}
}

func TestBootModulePendingJobsRefused(t *testing.T) {
	// Verify boot modules leaving microtask jobs behind are rejected.
	mod := CompiledModule{
		Name: "async.js",
		Code: "Promise.resolve().then(() => {});",
		Execute: func(vm *VM) (Value, error) {
			vm.Jobs = append(vm.Jobs, Job{Callee: UndefValue(), This: UndefValue()})
			return UndefValue(), nil
		},
	}
	_, diag := BuildBootImage([]CompiledModule{mod})
	if diag == nil || !strings.Contains(diag.Message, "pending microtask jobs") {
		t.Fatalf("expected pending microtask jobs diagnostic, got %v", diag)
	}
}

func TestBootModulesDigestDeterministicAndOrderSensitive(t *testing.T) {
	// Verify digest is deterministic, content-sensitive, order-sensitive, and TS-flag-sensitive.
	a := CompiledModule{Name: "a.js", Code: "1 + 1;"}
	b := CompiledModule{Name: "b.js", Code: "2 + 2;"}
	aTS := CompiledModule{Name: "a.js", Code: "1 + 1;", TypeScript: true}

	if BootModulesDigest([]CompiledModule{a}) != BootModulesDigest([]CompiledModule{a}) {
		t.Fatal("digest must be deterministic")
	}
	if BootModulesDigest([]CompiledModule{a}) == BootModulesDigest([]CompiledModule{b}) {
		t.Fatal("distinct modules must produce distinct digests")
	}
	if BootModulesDigest([]CompiledModule{a, b}) == BootModulesDigest([]CompiledModule{b, a}) {
		t.Fatal("digest must be order-sensitive")
	}
	if BootModulesDigest([]CompiledModule{a}) == BootModulesDigest([]CompiledModule{aTS}) {
		t.Fatal("TypeScript flag must alter boot digest")
	}
}

func TestBaseExtensionScopeIDDefault(t *testing.T) {
	// BaseExtension reports no capability scope digest.
	var ext Extension = BaseExtension{}
	if scope, ok := ext.ScopeID(); ok || scope != "" {
		t.Fatalf("expected no default scope, got (%q, %v)", scope, ok)
	}
}

func TestBuildBootImageSurfacesVMFatal(t *testing.T) {
	// A fatal diagnostic recorded on the VM during execution wins over the returned error.
	fatal := &Diagnostic{Kind: DiagnosticRangeError, Message: "out of memory"}
	mod := CompiledModule{
		Name: "fatal.js",
		Execute: func(vm *VM) (Value, error) {
			vm.Fatal = fatal
			return UndefValue(), errors.New("ignored")
		},
	}
	img, diag := BuildBootImage([]CompiledModule{mod})
	if img != nil || diag != fatal {
		t.Fatalf("expected fatal diagnostic %v, got img=%v diag=%v", fatal, img, diag)
	}
}

func TestBuildBootImagePreservesDiagnosticErrors(t *testing.T) {
	// A *Diagnostic returned from Execute is surfaced unchanged rather than re-wrapped.
	want := &Diagnostic{Kind: DiagnosticTypeError, Message: "not a function", Suggestions: []string{"check the call"}}
	mod := CompiledModule{
		Name: "typed.js",
		Execute: func(vm *VM) (Value, error) {
			return UndefValue(), want
		},
	}
	_, diag := BuildBootImage([]CompiledModule{mod})
	if diag != want {
		t.Fatalf("expected the original diagnostic, got %v", diag)
	}
	if diag.Error() != "TypeError: not a function" {
		t.Fatalf("unexpected diagnostic text %q", diag.Error())
	}
}

func TestInstallExportsUpdatesMatchingGlobalSlots(t *testing.T) {
	// Exports whose names match declared global slots must update those slots in place.
	mod := CompiledModule{
		Name:    "slots.js",
		Code:    "export const answer = 42;",
		Program: &Program{Protos: []*FuncProto{{NLocals: 1}}, Consts: []Value{NumValue(42)}},
		Execute: func(vm *VM) (Value, error) {
			answer := vm.Atoms.Intern("answer")
			other := vm.Atoms.Intern("other")
			vm.GlobalNames = []Atom{other, answer}
			vm.Globals = []Value{BoolValue(true), UndefValue()}
			vm.Cells = append(vm.Cells, Slot{Val: NumValue(1)})

			exportObj := NewObj(&vm.Realm.ObjectProto, KindPlain)
			exportObj.SetProp(answer, PropSlot{Value: NumValue(42), Enumerable: true})
			return ObjValue(vm.Heap.Alloc(exportObj)), nil
		},
	}
	img, diag := BuildBootImage([]CompiledModule{mod})
	if diag != nil {
		t.Fatalf("unexpected diagnostic: %v", diag)
	}
	if len(img.Globals) != 2 || img.Globals[1].Num != 42 || !img.Globals[0].Bool {
		t.Fatalf("expected global slot 'answer' updated to 42, got %+v", img.Globals)
	}
	if len(img.Protos) != 1 || len(img.Consts) != 1 || len(img.Cells) != 1 {
		t.Fatalf("expected boot program tables to be cached, got protos=%d consts=%d cells=%d",
			len(img.Protos), len(img.Consts), len(img.Cells))
	}

	// Cloned VMs carry the loaded boot sources and a base that includes boot cells.
	vm := img.NewVM(nil, Limits{})
	if vm.LoadedCode == nil || len(vm.LoadedCode.Sources) != 1 || vm.LoadedCode.Sources[0].Name != "slots.js" {
		t.Fatalf("expected boot module source on cloned VM, got %+v", vm.LoadedCode)
	}
	if vm.SnapshotBase.Cells != 1 || vm.Host.BootImage != img || vm.Host.BootDigest != img.Digest {
		t.Fatalf("unexpected cloned VM base/host: base=%+v", vm.SnapshotBase)
	}
}

func TestInstallExportsRejectsInvalidObjectID(t *testing.T) {
	// An export value referencing a nonexistent heap object must produce a diagnostic.
	mod := CompiledModule{
		Name: "bad.js",
		Execute: func(vm *VM) (Value, error) {
			return ObjValue(ID(1 << 20)), nil
		},
	}
	_, diag := BuildBootImage([]CompiledModule{mod})
	if diag == nil || !strings.Contains(diag.Message, "invalid export object id") {
		t.Fatalf("expected invalid export object id diagnostic, got %v", diag)
	}
}
