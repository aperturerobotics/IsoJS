package vm

import (
	"reflect"
	"testing"
)

// markDecided classifies every Vm field for the collector's root scan in
// mark.go. A field is a root the scan marks, or the reason it is not one. A
// field added since fails TestMarkFieldsDecided until it is classified here
// and, when it can hold a reference, marked by roots.
var markDecided = map[string]string{
	"Heap":           "the heap itself; roots name its slots",
	"Cells":          "reached: a local slot, a frame, a closure or a global names each",
	"freeCells":      "indices",
	"Atoms":          "string arena; AtomStrs is a root, the rest is reached",
	"Stack":          "root",
	"Frames":         "root: Extra, GenID and Resume.CollectID",
	"spareFrames":    "spare frames; takeFrame's caller sets every field before use",
	"spareSaved":     "spare saved frames; cleared on return and overwritten on reuse",
	"lineStarts":     "source offsets",
	"lastLineCol":    "source position cache",
	"handlers":       "pc and sp pairs",
	"pendingExit":    "root",
	"pendingThrow":   "root",
	"argSlab":        "carved argument blocks; a frame's Extra or a native above the safe depth holds each",
	"Realm":          "root: every Id field, BytesProtos and BytesCtors",
	"RegExpFactory":  "Go function",
	"RegExpRestore":  "Go function",
	"hostRestorers":  "Go functions",
	"TypedGet":       "Go function",
	"TypedSet":       "Go function",
	"BuiltinText":    "Go function",
	"Names":          "atom table; atoms are permanent",
	"Globals":        "root",
	"GlobalNames":    "atoms",
	"GlobalMap":      "root",
	"GlobalObj":      "root",
	"globalAt":       "numbers: property list position hints",
	"proxied":        "flag",
	"Consts":         "root",
	"Protos":         "bytecode; operands index Consts, Cells and atoms",
	"templates":      "Go strings",
	"templateObjs":   "root",
	"Jobs":           "root: the pending queue",
	"Inbox":          "root",
	"Coroutines":     "root: promise and saved frames",
	"freeCoroutines": "indices",
	"Logs":           "Go strings",
	"Host":           "root: Queued, ReadyTasks and Suggestions",
	"Limits":         "numbers",
	"caps":           "numbers",
	"Start":          "time",
	"budget":         "number",
	"budgetStart":    "number",
	"DateClock":      "clock",
	"cpu":            "clock",
	"Fatal":          "kind and Go string",
	"Outcome":        "root",
	"fastOut":        "scratch: callNativeData reads a FastFn's write back before any safe point",
	"nativeDepth":    "number",
	"runDepth":       "number",
	"reads":          "root: the memoized getter reads",
	"closureRuns":    "number",
	"inlineConvert":  "flag",
	"walk":           "flag",
	"walkAt":         "numbers: property list positions",
	"keyAt":          "number: a property list position hint",
	"enumKeys":       "cleared: collect drops it before freeing strings",
	"forInSpare":     "cleared: collect drops it before marking",
	"entriesSpare":   "cleared: collect drops it before marking",
	"indexAccessors": "flag",
	"accessorKeys":   "bits per atom; an Atom is no heap Id",
	"CharStrs":       "root",
	"CharVals":       "the CharStrs strings",
	"elemRead":       "number: a decoded numeric typed array element",
	"Rng":            "number",
	"SuspendWanted":  "flag",
	"Suspended":      "flag",
	"interrupted":    "flag",
	"RoundtripEvery": "number",
	"ResumableRun":   "flag",
	"bigints":        "weak: pruned after each mark by dropDeadInterns",
	"bigKeyBuf":      "bytes",
	"HeapMeter":      "byte counts",
	"Slice":          "times",
	"driveUntil":     "root",
	"held":           "root",
	"gc":             "collector state",
	"extraRoots":     "root: the embedding's holders",
	"getterRead":     "the getter a read runs, held by the read's property while it runs",
	"superRead":      "a flag, set and cleared within one super read",
	"superReadBase":  "the home object's prototype, which the running method holds",
	"Console":        "Go host state: holds no VM Id, Value, or StrID",
	"Modules":        "Go host state: registers its own VM Value caches via extraRoots",
}

// TestMarkFieldsDecided fails when Vm gains a field the root scan was not
// written for, or when markDecided names a field Vm no longer has.
func TestMarkFieldsDecided(t *testing.T) {
	// Every field must be classified, and every classification a field.
	vt := reflect.TypeFor[Vm]()
	seen := map[string]bool{}
	for i := range vt.NumField() {
		name := vt.Field(i).Name
		seen[name] = true
		if _, ok := markDecided[name]; !ok {
			t.Errorf("Vm.%s is new: mark it in roots (mark.go) if it can hold an Id, Value or StrID, then classify it in markDecided", name)
		}
	}
	for name := range markDecided {
		if !seen[name] {
			t.Errorf("markDecided names Vm.%s, which no longer exists", name)
		}
	}
}

// TestMarkRealm checks that the mark reaches every object the realm names,
// so an intrinsic added to Realm cannot be ruined by a collection.
func TestMarkRealm(t *testing.T) {
	// Point each Id in the realm at a new object, then mark.
	v := New(RunHost{}, Limits{}, NewStrings())
	rv := reflect.ValueOf(&v.Realm).Elem()
	idType := reflect.TypeFor[Id]()
	var want []Id
	fresh := func(f reflect.Value) {
		id := v.Alloc(NewObj(NoID, ObjPlain))
		f.Set(reflect.ValueOf(id))
		want = append(want, id)
	}
	for i := range rv.NumField() {
		f := rv.Field(i)
		switch {
		case f.Type() == idType:
			fresh(f)
		case f.Kind() == reflect.Array && f.Type().Elem() == idType:
			for j := range f.Len() {
				fresh(f.Index(j))
			}
		}
	}
	live, err := v.markLive()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range want {
		if !live.hasObj(id) {
			t.Errorf("realm object %d is not marked: add its Realm field to marker.realm", id)
		}
	}
}

// TestCollectRuinsOnlyUnreached checks one ruin mode collection end to
// end: an object a global names survives, and one nothing names is ruined.
func TestCollectRuinsOnlyUnreached(t *testing.T) {
	// Keep one object in a global, drop another, and collect.
	v := New(RunHost{}, Limits{}, NewStrings())
	kept := v.Alloc(NewObj(NoID, ObjPlain))
	dropped := v.Alloc(NewObj(NoID, ObjPlain))
	v.Globals = append(v.Globals, ObjValue(kept))
	v.gc.ruin = true
	v.collect()
	if _, err := v.CollectStats(); err != nil {
		t.Fatal(err)
	}
	if _, ok := v.Heap.Get(kept).Payload.(*freedSlot); ok {
		t.Error("the object a global names was ruined")
	}
	if _, ok := v.Heap.Get(dropped).Payload.(*freedSlot); !ok {
		t.Error("the object nothing names survived")
	}
}

// TestCollectFreesAndReuses checks that a collection frees exactly the
// unreached object and string slots, that the allocators reuse them lowest
// first, and that the live counts the limits read drop by what was freed.
func TestCollectFreesAndReuses(t *testing.T) {
	// Keep one object and one string in globals, drop two of each.
	v := New(RunHost{}, Limits{}, NewStrings())
	kept := v.Alloc(NewObj(NoID, ObjPlain))
	gone1 := v.Alloc(NewObj(NoID, ObjPlain))
	gone2 := v.Alloc(NewObj(NoID, ObjPlain))
	keptStr := v.Atoms.Alloc("kept")
	goneStr := v.Atoms.Alloc("gone")
	v.Atoms.Alloc("gone too")
	v.Globals = append(v.Globals, ObjValue(kept), StrValue(keptStr))
	objs, strs := v.Heap.Live(), v.Atoms.Live()

	// Collect, then check the counts and that the kept slots are intact.
	v.collect()
	if _, err := v.CollectStats(); err != nil {
		t.Fatal(err)
	}
	if got := v.Heap.Live(); got != objs-2 {
		t.Errorf("live objects after collect = %d, want %d", got, objs-2)
	}
	if got := v.Atoms.Live(); got != strs-2 {
		t.Errorf("live strings after collect = %d, want %d", got, strs-2)
	}
	if got := v.Atoms.Get(keptStr); got != "kept" {
		t.Errorf("kept string reads %q", got)
	}

	// The next allocations take the freed slots, lowest first, clean.
	if id := v.Alloc(NewObj(v.Realm.ObjectProto, ObjArray)); id != gone1 {
		t.Errorf("first reused object = %d, want %d", id, gone1)
	} else if o := v.Heap.Get(id); o.Kind != ObjArray || o.Proto != v.Realm.ObjectProto || len(o.Props.List) != 0 || o.Payload != nil {
		t.Errorf("reused object = %+v, want a clean array", o)
	}
	if id := v.Alloc(NewObj(NoID, ObjPlain)); id != gone2 {
		t.Errorf("second reused object = %d, want %d", id, gone2)
	}
	if id := v.Atoms.Alloc("new"); id != goneStr || v.Atoms.Get(id) != "new" {
		t.Errorf("reused string = %d %q, want %d \"new\"", id, v.Atoms.Get(id), goneStr)
	}
}

// TestCollectGap checks the trigger's spacing: at least gcMinGap, at least
// the live count, and at most half the headroom below the limit.
func TestCollectGap(t *testing.T) {
	for _, c := range []struct{ live, limit, want int }{
		{10, DefaultMaxObjects, gcMinGap},
		{300_000, DefaultMaxObjects, 300_000},
		{1_500_000, 2_000_000, 250_000},
		{2_000_000, 2_000_000, 1},
	} {
		if got := collectGap(c.live, c.limit); got != uint64(c.want) {
			t.Errorf("collectGap(%d, %d) = %d, want %d", c.live, c.limit, got, c.want)
		}
	}
}

// TestHostUnsafeInDriveHook checks that HostUnsafe withdraws the safe
// depth a drive in progress declared. The drive loop calls OnLaunch at
// native depth zero, where that depth still matches, so a drive the hook
// started inside HostUnsafe reached its safe point while an object the
// hook kept only in a Go local was unrooted, and ruin mode ruined it.
func TestHostUnsafeInDriveHook(t *testing.T) {
	// A ruin-stressed VM with one queued host call, so the drive launches.
	v := New(RunHost{}, Limits{Collect: true}, NewStrings())
	v.StressCollect(true)
	v.Host.Queued = []Id{v.NewPromise()}

	// The hook holds an object in a Go local, allocates past the stress
	// gap, and drives again inside HostUnsafe.
	hooked := false
	v.Host.OnLaunch = func(v *Vm) {
		v.Host.Queued = nil
		v.HostUnsafe(func() {
			held := v.Alloc(NewObj(NoID, ObjPlain))
			for range 2000 {
				v.Alloc(NewObj(NoID, ObjPlain))
			}
			before, _ := v.CollectStats()
			v.Drive()
			after, _ := v.CollectStats()
			hooked = true
			if _, ok := v.Heap.Get(held).Payload.(*freedSlot); ok || after != before {
				t.Error("a collection ran inside HostUnsafe in the launch hook")
			}
		})
	}
	v.HostSafe(func() { v.Drive() })
	if !hooked {
		t.Fatal("the launch hook did not run")
	}
}

// TestHeldLocalsBlockHostEntry checks that while a Go frame holds Values in
// locals across a nested run, as a generator resume does, a host entry
// inside HostSafe declares no safe depth. A budget check inside the resumed
// run can call OnLaunch at native depth zero, and a drive from that hook
// would otherwise collect while the resume's locals are unrooted.
func TestHeldLocalsBlockHostEntry(t *testing.T) {
	// A ruin-stressed VM inside HostSafe, holding as a resume does.
	v := New(RunHost{}, Limits{Collect: true}, NewStrings())
	v.StressCollect(true)
	v.HostSafe(func() {
		prev := v.holdLocals()
		defer v.releaseLocals(prev)

		// Keep an object only in a local, allocate past the stress gap,
		// and drive as a hook would.
		held := v.Alloc(NewObj(NoID, ObjPlain))
		for range 2000 {
			v.Alloc(NewObj(NoID, ObjPlain))
		}
		before, _ := v.CollectStats()
		v.Drive()
		after, _ := v.CollectStats()
		if _, ok := v.Heap.Get(held).Payload.(*freedSlot); ok || after != before {
			t.Error("a host entry collected while a Go frame held its locals")
		}
	})
}

// TestRestoreRestartsCollectClocks checks that a restore restarts the
// collection trigger. The restored string table's allocation clock starts
// at its buffer count, so a trigger kept from a long session before the
// restore would let a program that allocates only strings reach the string
// limit without collecting.
func TestRestoreRestartsCollectClocks(t *testing.T) {
	// A long session's trigger, far past the strings it now holds.
	v := New(RunHost{}, Limits{Collect: true}, NewStrings())
	blob, err := v.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	v.gc.nextObjs, v.gc.nextStrs = 1<<40, 1<<40
	v.gc.objs, v.gc.strs = 1<<40, 1<<40
	if err := v.RestoreSnapshot(blob, nil); err != nil {
		t.Fatal(err)
	}

	// The minimum gap of string allocations requests a collection.
	v.collectDue()
	for range gcMinGap {
		v.Atoms.Alloc("s")
	}
	v.collectDue()
	if !v.gc.wanted {
		t.Fatalf("no collection wanted after %d string allocations past the restore", gcMinGap)
	}
}

// TestAllocClocksCountReuse checks that the derived allocation clocks
// advance by one for each object and string handed out, whether pushed
// or reused from a free list, and that a sweep leaves them where they
// were.
func TestAllocClocksCountReuse(t *testing.T) {
	// Allocate garbage, then read the clocks across a collection.
	v := New(RunHost{}, Limits{Collect: true}, NewStrings())
	for i := range 50 {
		v.NewObject()
		v.Atoms.Alloc(string(rune('a'+i%26)) + "junk")
	}
	objs, strs := v.Heap.clock(), v.Atoms.clock()
	v.collect()
	if v.Heap.clock() != objs || v.Atoms.clock() != strs {
		t.Fatalf("sweep moved the clocks from %d, %d to %d, %d", objs, strs, v.Heap.clock(), v.Atoms.clock())
	}

	// Reuse freed slots, then push past them; each counts once.
	free := len(v.Heap.free)
	if free == 0 || len(v.Atoms.free) == 0 {
		t.Fatal("the collection freed nothing to reuse")
	}
	for i := range free + 3 {
		v.NewObject()
		v.Atoms.Alloc(string(rune('a'+i%26)) + "next")
	}
	if got := v.Heap.clock() - objs; got != uint64(free+3) {
		t.Errorf("object clock advanced %d, want %d", got, free+3)
	}
	if got := v.Atoms.clock() - strs; got != uint64(free+3) {
		t.Errorf("string clock advanced %d, want %d", got, free+3)
	}
}

// TestCollectCompactsAccessors checks that a collection drops the accessor
// entries no property names, keeps one entry for Props that share an index,
// and leaves every surviving property reading its own halves.
func TestCollectCompactsAccessors(t *testing.T) {
	// Redefine one kept accessor many times, copy it to a second kept
	// object, and give a dropped object one of its own.
	v := New(RunHost{}, Limits{}, NewStrings())
	kept := v.Alloc(NewObj(NoID, ObjPlain))
	copied := v.Alloc(NewObj(NoID, ObjPlain))
	dropped := v.Alloc(NewObj(NoID, ObjPlain))
	key := v.Atoms.Intern("x")
	v.Heap.Get(kept).Props.PushNew(key, UndefValue(), PropDefault)
	p := &v.Heap.Get(kept).Props.List[0]
	for i := range 4 * v.Heap.Len() {
		get := NumValue(float64(i))
		v.Heap.SetAccessor(p, &get, nil)
	}
	v.Heap.Get(copied).Props.List = append(v.Heap.Get(copied).Props.List, *p)
	set := NumValue(-1)
	v.Heap.Get(dropped).Props.PushNew(key, UndefValue(), PropDefault)
	v.Heap.SetAccessor(&v.Heap.Get(dropped).Props.List[0], nil, &set)
	v.Globals = append(v.Globals, ObjValue(kept), ObjValue(copied))

	// Collect: one entry is left, and both copies read the last getter.
	v.collect()
	if _, err := v.CollectStats(); err != nil {
		t.Fatal(err)
	}
	if len(v.Heap.accs) != 1 {
		t.Fatalf("accessor entries after collect = %d, want 1", len(v.Heap.accs))
	}
	want := float64(4*v.Heap.Len() - 1)
	for _, id := range []Id{kept, copied} {
		q := &v.Heap.Get(id).Props.List[0]
		if g := v.Heap.Getter(q); g == nil || g.Num != want || v.Heap.Setter(q) != nil {
			t.Errorf("object %d's accessor after collect = %v, %v", id, g, v.Heap.Setter(q))
		}
	}
}

// TestBetweenRunsRequiresSafeHost checks that a session boundary cannot
// collect through a native or a host that still holds unrooted locals.
func TestBetweenRunsRequiresSafeHost(t *testing.T) {
	// Make a collection due, with one explicitly held value.
	v := New(RunHost{}, Limits{}, NewStrings())
	kept := v.NewObject()
	defer v.Release(v.Hold(ObjValue(kept)))
	for range gcMinGap {
		v.NewObject()
	}

	// An unsafe host or nested entry must leave the arena alone.
	v.CollectBetweenRuns()
	v.HostUnsafe(func() { v.HostSafe(v.CollectBetweenRuns) })
	v.HostSafe(func() {
		prev := v.enterSafe(1)
		v.CollectBetweenRuns()
		v.gc.safe = prev
	})
	if runs, err := v.CollectStats(); runs != 0 || err != nil {
		t.Fatalf("unsafe collections: %d, %v", runs, err)
	}

	// The outer host can reclaim the garbage once and keep its result.
	v.HostSafe(v.CollectBetweenRuns)
	if runs, err := v.CollectStats(); runs != 1 || err != nil {
		t.Fatalf("boundary collections: %d, %v", runs, err)
	}
	if v.Heap.Get(kept).Proto != v.Realm.ObjectProto || v.Heap.Len()-v.Heap.Live() < gcMinGap {
		t.Fatal("wrong boundary roots")
	}
}

// TestMarkWeakMapChainFallback checks that drainWeak resolves multi-hop
// WeakMap ephemeron chains past the two-pass fast path via the waiting-map
// fallback while still dropping entries whose keys are unreachable.
func TestMarkWeakMapChainFallback(t *testing.T) {
	// Build a 5-hop ephemeron chain k0 -> k1 -> k2 -> k3 -> k4 -> k5 plus one
	// unreachable entry deadK -> deadV inside one WeakMap.
	v := New(RunHost{}, Limits{}, NewStrings())
	m := NewWeakTable()
	wm := v.Alloc(Obj{Proto: v.Realm.ObjectProto, Kind: ObjWeakMap, Payload: m})
	keys := make([]Id, 6)
	for i := range keys {
		keys[i] = v.NewObject()
	}
	for i := range 5 {
		m.Set(keys[i], ObjValue(keys[i+1]))
	}
	deadK := v.NewObject()
	deadV := v.NewObject()
	m.Set(deadK, ObjValue(deadV))

	// Root only the WeakMap and the chain head k0.
	v.Globals = append(v.Globals, ObjValue(wm), ObjValue(keys[0]))

	// Mark and confirm every link in the 5-hop chain stays live while the dead
	// pair stays unmarked.
	live, err := v.markLive()
	if err != nil {
		t.Fatal(err)
	}
	for i, id := range keys {
		if !live.hasObj(id) {
			t.Fatalf("chain object %d (id %d) was not marked live", i, id)
		}
	}
	if live.hasObj(deadK) || live.hasObj(deadV) {
		t.Fatalf("unreachable weak entry marked live: deadK=%v deadV=%v", live.hasObj(deadK), live.hasObj(deadV))
	}
}
