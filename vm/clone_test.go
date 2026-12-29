package vm

import (
	"reflect"
	"slices"
	"testing"
)

// cloneDecided lists every Vm field as of Clone's writing. Clone copies the
// template's heap, strings, realm, names, globals and installer hooks, and
// gives every other field the value assemble gives a new VM. A field added
// since then fails TestCloneFieldsDecided until Clone handles it and it is
// added here.
var cloneDecided = []string{
	"Heap", "Cells", "freeCells", "Atoms", "Stack", "Frames", "spareFrames", "spareSaved", "lineStarts", "lastLineCol",
	"handlers", "pendingExit", "pendingThrow", "argSlab", "Realm",
	"RegExpFactory", "RegExpRestore", "hostRestorers", "TypedGet", "TypedSet", "BuiltinText", "Console", "Modules", "Names", "Globals",
	"GlobalNames", "GlobalMap", "GlobalObj", "globalAt", "proxied", "Consts", "Protos", "templates",
	"templateObjs", "Jobs", "Inbox", "Coroutines", "freeCoroutines", "Logs",
	"Host", "Limits", "caps", "Start", "budget", "budgetStart", "DateClock", "cpu",
	"Fatal", "Outcome", "fastOut", "nativeDepth", "reads", "runDepth", "closureRuns", "inlineConvert", "walk", "walkAt", "keyAt", "enumKeys", "forInSpare", "entriesSpare", "indexAccessors", "accessorKeys", "CharStrs", "CharVals", "elemRead", "Rng",
	"SuspendWanted", "Suspended", "interrupted", "RoundtripEvery",
	"ResumableRun", "bigints", "bigKeyBuf", "HeapMeter", "Slice",
	"driveUntil", "held", "extraRoots", "gc", "getterRead", "superRead", "superReadBase",
}

// TestCloneFieldsDecided fails when Vm gains a field Clone was not written
// for, so a new piece of VM state cannot be shared between clones unnoticed.
func TestCloneFieldsDecided(t *testing.T) {
	// Compare Vm's fields with the decided list.
	vt := reflect.TypeFor[Vm]()
	for i := range vt.NumField() {
		if name := vt.Field(i).Name; !slices.Contains(cloneDecided, name) {
			t.Errorf("Vm.%s is new: decide in Clone whether a clone copies, shares or resets it, then add it to cloneDecided", name)
		}
	}
}

// TestCloneRefusesRunVM checks that Clone panics on a VM that holds state a
// run creates, which it would otherwise share or drop.
func TestCloneRefusesRunVM(t *testing.T) {
	// A VM with a cell has run code.
	v := New(RunHost{}, Limits{}, NewStrings())
	v.newCell()
	defer func() {
		if recover() == nil {
			t.Fatal("Clone of a VM with a cell did not panic")
		}
	}()
	v.Clone(RunHost{}, Limits{})
}

// TestCloneRefusesPayload checks that Clone panics on an object whose payload
// Heap.clone cannot copy, and leaves the template uncloned.
func TestCloneRefusesPayload(t *testing.T) {
	// A bytes view is a payload Heap.clone would share by mistake.
	v := New(RunHost{}, Limits{}, NewStrings())
	v.Alloc(Obj{Kind: ObjBytes, Payload: &BytesView{}})
	defer func() {
		if recover() == nil {
			t.Fatal("Clone of a VM holding a bytes view did not panic")
		}
		if v.Heap.cloned != 0 {
			t.Fatal("refused Clone marked the template cloned")
		}
	}()
	v.Clone(RunHost{}, Limits{})
}

// TestCloneSharesShapes checks that a clone of a template whose shape tree is
// still empty gives objects that grow the same keys one shared shape, so
// inline caches in the clone hit as they do in a new VM.
func TestCloneSharesShapes(t *testing.T) {
	// Grow two objects by the same key in a clone of an empty-tree template.
	tmpl := New(RunHost{}, Limits{}, NewStrings())
	tmpl.Heap.shapes = nil
	v := tmpl.Clone(RunHost{}, Limits{})
	key := v.Atoms.Intern("x")
	a, b := v.Heap.addShape(0, 0, key), v.Heap.addShape(0, 0, key)
	if a == 0 || a != b || a >= uniqueShapes {
		t.Fatalf("clone shapes for one key: %d and %d, want one shared tree shape", a, b)
	}

	// A clone grows its tree apart from the template's, so literal cache
	// entries filled against the template's tag never match the clone.
	if tag := tmpl.Heap.literalTag(); v.Heap.tag != 0 || v.Heap.literalTag() == tag {
		t.Fatalf("clone literal tag %d, template tag %d, want distinct", v.Heap.tag, tag)
	}
}

// TestCloneKeepsFreeLists checks that a clone of a template that has
// collected gets the template's free slots: the heap's live count and the
// string table's live count both describe the clone's own free list, and the
// clone's next allocations reuse those slots.
func TestCloneKeepsFreeLists(t *testing.T) {
	// Drop objects and strings in a template, then collect them.
	tmpl := New(RunHost{}, Limits{Collect: true}, NewStrings())
	for i := range 100 {
		tmpl.NewObject()
		tmpl.Atoms.Alloc(string(rune('a'+i%26)) + "garbage")
	}
	tmpl.collect()
	if len(tmpl.Heap.free) == 0 || len(tmpl.Atoms.free) == 0 {
		t.Fatalf("template freed %d objects and %d strings, want both", len(tmpl.Heap.free), len(tmpl.Atoms.free))
	}

	// The clone counts the same free slots and reuses one.
	v := tmpl.Clone(RunHost{}, Limits{Collect: true})
	if v.Heap.Live() != tmpl.Heap.Live() || v.Atoms.Live() != tmpl.Atoms.Live() || v.Heap.clock() != tmpl.Heap.clock() {
		t.Fatalf("clone: %d live objects against %d, %d live strings against %d, clock %d against %d",
			v.Heap.Live(), tmpl.Heap.Live(), v.Atoms.Live(), tmpl.Atoms.Live(), v.Heap.clock(), tmpl.Heap.clock())
	}
	if id := v.NewObject(); int(id) >= tmpl.Heap.Len() {
		t.Fatalf("clone's new object took slot %d past the template's %d", id, tmpl.Heap.Len())
	}
}

// TestCloneCompactsAccessors checks that a clone's collection compacts the
// accessor table it shares with its template without changing the
// template's, and keeps the accessor of a built-in object no root reaches,
// which the sweep never frees.
func TestCloneCompactsAccessors(t *testing.T) {
	// Give a template object an accessor and leave it unreachable.
	tmpl := New(RunHost{}, Limits{Collect: true}, NewStrings())
	key := tmpl.Atoms.Intern("x")
	base := tmpl.NewObject()
	tmpl.Heap.Get(base).Props.PushNew(key, UndefValue(), PropDefault)
	get := NumValue(7)
	tmpl.Heap.SetAccessor(&tmpl.Heap.Get(base).Props.List[0], &get, nil)
	before := append([]accessor(nil), tmpl.Heap.accs...)

	// Redefine a clone object's accessor until the table is due, then
	// collect in the clone.
	v := tmpl.Clone(RunHost{}, Limits{Collect: true})
	own := v.NewObject()
	v.Globals = append(v.Globals, ObjValue(own))
	v.Heap.Get(own).Props.PushNew(key, UndefValue(), PropDefault)
	for i := 0; !v.Heap.accessorsDue(); i++ {
		g := NumValue(float64(i))
		v.Heap.SetAccessor(&v.Heap.Get(own).Props.List[0], &g, nil)
	}
	v.collect()
	if _, err := v.CollectStats(); err != nil {
		t.Fatal(err)
	}

	// The clone keeps the built-in's entry and its own last one, and the
	// template's table is as it was.
	if g := v.Heap.Getter(&v.Heap.Get(base).Props.List[0]); g == nil || g.Num != 7 {
		t.Errorf("clone's built-in accessor after collect = %v, want 7", g)
	}
	if v.Heap.accessorsDue() || len(v.Heap.accs) > len(before)+1 {
		t.Errorf("clone table holds %d entries after collect, want at most %d", len(v.Heap.accs), len(before)+1)
	}
	if !reflect.DeepEqual(tmpl.Heap.accs, before) {
		t.Error("the clone's compaction changed the template's table")
	}
	if g := tmpl.Heap.Getter(&tmpl.Heap.Get(base).Props.List[0]); g == nil || g.Num != 7 {
		t.Errorf("template's accessor after the clone collected = %v, want 7", g)
	}
}

// TestCloneSharesNatives checks that clones share the template's native
// payloads and that OwnNative gives a writer a private copy: a write in one
// clone reaches neither the template nor another clone, and a native the
// clone made itself is written in place.
func TestCloneSharesNatives(t *testing.T) {
	// Install one native in a template and clone it twice.
	tmpl := New(RunHost{}, Limits{}, NewStrings())
	f := tmpl.NewNativeFunc("f", nil).Obj()
	a, b := tmpl.Clone(RunHost{}, Limits{}), tmpl.Clone(RunHost{}, Limits{})
	if a.Heap.Get(f).Native() != tmpl.Heap.Get(f).Native() {
		t.Fatal("a clone copied a native payload it could share")
	}

	// Write through OwnNative in one clone.
	nd := a.Heap.OwnNative(f)
	nd.Length = 3
	if got := a.Heap.Get(f).Native(); got != nd || got.Length != 3 {
		t.Fatalf("clone reads %+v after its write", got)
	}
	if tmpl.Heap.Get(f).Native().Length != 0 || b.Heap.Get(f).Native().Length != 0 {
		t.Fatal("a clone's write reached the template or another clone")
	}

	// The clone copies once: a second write takes the same private payload.
	if a.Heap.OwnNative(f) != nd {
		t.Fatal("OwnNative copied a payload the clone already owned")
	}

	// A native made after the clone is the clone's own.
	g := a.NewNativeFunc("g", nil).Obj()
	if a.Heap.OwnNative(g) != a.Heap.Get(g).Native() {
		t.Fatal("OwnNative copied a native the clone made")
	}

	// Once a clone is itself cloned, its writes copy too, so the payload
	// it made and the one it owned stay as its own clone read them.
	c := a.Clone(RunHost{}, Limits{})
	a.Heap.OwnNative(g).Length = 5
	a.Heap.OwnNative(f).Length = 6
	if c.Heap.Get(g).Native().Length != 0 || c.Heap.Get(f).Native().Length != 3 {
		t.Fatal("a cloned VM's write reached its clone")
	}

	// The template's own later write reaches no clone either.
	tmpl.Heap.OwnNative(f).Length = 9
	if b.Heap.Get(f).Native().Length != 0 {
		t.Fatal("a template's write after Clone reached a clone")
	}
}
