package snapshot

import (
	"math"
	"strings"
	"testing"
	"unsafe"
)

func TestAllocatedBytesTotalAndAddAssign(t *testing.T) {
	// Verify normal summation and saturating overflow behavior.
	a := AllocatedBytes{
		HeapChunks:   10,
		HeapPayload:  20,
		ProtosOwned:  30,
		ProtosShared: 40,
		Atoms:        50,
		VMTables:     60,
		Host:         70,
	}
	if got := a.Total(); got != 280 {
		t.Fatalf("expected total 280, got %d", got)
	}

	b := AllocatedBytes{HeapChunks: math.MaxUint64 - 5, Host: 30}
	a.AddAssign(b)
	if a.HeapChunks != math.MaxUint64 {
		t.Fatalf("expected saturated HeapChunks, got %d", a.HeapChunks)
	}
	if a.Host != 100 {
		t.Fatalf("expected Host 100, got %d", a.Host)
	}
	if a.Total() != math.MaxUint64 {
		t.Fatalf("expected saturated Total, got %d", a.Total())
	}
}

func TestFreshVMBreakdownIsNonZeroAndConsistent(t *testing.T) {
	// Measure a fresh VM and verify all core categories contribute to Total.
	vm := NewVM(BareRunHost(), Limits{}, FreshStrings())
	stats := MeasureAllocated(vm, nil)

	if stats.HeapChunks == 0 {
		t.Fatal("expected nonzero HeapChunks on fresh VM")
	}
	if stats.Atoms == 0 {
		t.Fatal("expected nonzero Atoms on fresh VM")
	}
	if stats.ProtosOwned == 0 {
		t.Fatal("expected nonzero ProtosOwned for native proto on fresh VM")
	}
	sum := stats.HeapChunks + stats.HeapPayload + stats.ProtosOwned + stats.ProtosShared + stats.Atoms + stats.VMTables + stats.Host
	if stats.Total() != sum {
		t.Fatalf("Total() %d != manual sum %d", stats.Total(), sum)
	}
}

func TestNilVMReportsZeroAllocatedBytes(t *testing.T) {
	// Inactive/nil VM must report zero across all categories.
	stats := MeasureAllocated(nil, nil)
	if stats != (AllocatedBytes{}) || stats.Total() != 0 {
		t.Fatalf("expected zero AllocatedBytes for nil VM, got %+v", stats)
	}
}

func TestSpikeGrowsHeapChunksAndGCShrinks(t *testing.T) {
	// Allocate a large burst of objects and verify HeapChunks grows, then shrinks after GC.
	vm := NewVM(BareRunHost(), Limits{}, FreshStrings())
	before := MeasureAllocated(vm, nil)

	for range 500 {
		vm.Heap.Alloc(NewObj(&vm.Realm.ObjectProto, KindPlain))
	}
	peak := MeasureAllocated(vm, nil)
	if peak.HeapChunks <= before.HeapChunks {
		t.Fatalf("expected HeapChunks to grow: before=%d peak=%d", before.HeapChunks, peak.HeapChunks)
	}

	vm.Heap.Objs = vm.Heap.Objs[:vm.SnapshotBase.Heap]
	vm.Heap.ShrinkToFit()
	after := MeasureAllocated(vm, nil)
	if after.HeapChunks >= peak.HeapChunks {
		t.Fatalf("expected HeapChunks to shrink after GC: peak=%d after=%d", peak.HeapChunks, after.HeapChunks)
	}
}

func TestSharedBootImageDedupsFuncProtoAndMetaAcrossVMs(t *testing.T) {
	// Build a boot image with a compiled prototype and clone two VMs from it.
	sharedProto := &FuncProto{
		Code:    make([]Op, 32),
		IC:      make([]uint64, 8),
		NLocals: 4,
		Meta:    &ProtoMeta{Name: "bootFn", Pos: make([]uint32, 32), Source: "function bootFn() {}"},
	}
	mod := CompiledModule{
		Name:    "boot.js",
		Code:    "function bootFn() {}",
		Program: &Program{Protos: []*FuncProto{sharedProto}},
	}
	img, diag := BuildBootImage([]CompiledModule{mod})
	if diag != nil {
		t.Fatalf("unexpected diagnostic: %v", diag)
	}

	vm1 := img.NewVM(nil, Limits{})
	vm2 := img.NewVM(nil, Limits{})

	seen := make(map[uintptr]struct{})
	first := MeasureAllocated(vm1, seen)
	second := MeasureAllocated(vm2, seen)

	if first.ProtosShared == 0 {
		t.Fatal("expected first VM to charge shared boot prototypes")
	}
	if second.ProtosShared != 0 {
		t.Fatalf("expected second VM to dedup shared boot prototypes to 0, got %d", second.ProtosShared)
	}
}

func TestHostAndPayloadAccountingTracksRichObjectsAndDedupSharedBytes(t *testing.T) {
	// Populate VM with collections, RegExp, URL, Headers, BigInt, Error, Bound, and shared TypedArrays.
	vm := NewVM(BareRunHost(), Limits{}, FreshStrings())
	sharedBuf := NewSharedBytes(make([]byte, 4096))

	mObj := NewObj(&vm.Realm.ObjectProto, KindMap)
	mObj.Map = &OrderedMap{Entries: []OrderedEntry{{Key: NumValue(1), Val: NumValue(2)}}}
	vm.Heap.Alloc(mObj)

	reObj := NewObj(&vm.Realm.ObjectProto, KindRegExp)
	reObj.RegExp = &RegExpData{Source: "hello_[0-9]+_world", Flags: "gi"}
	vm.Heap.Alloc(reObj)

	urlObj := NewObj(&vm.Realm.ObjectProto, KindURL)
	urlObj.URLHref = "https://example.com/path/to/resource?a=1&b=2&c=3"
	vm.Heap.Alloc(urlObj)

	hdObj := NewObj(&vm.Realm.ObjectProto, KindHeaders)
	hdObj.Headers = [][2]string{{"content-type", "application/json"}, {"x-custom", "value"}}
	vm.Heap.Alloc(hdObj)

	bigObj := NewObj(&vm.Realm.ObjectProto, KindBigIntObj)
	bigObj.BigIntHex = strings.Repeat("ff", 64)
	vm.Heap.Alloc(bigObj)

	errObj := NewObj(&vm.Realm.ObjectProto, KindError)
	errObj.ErrorName = "Error"
	errObj.ErrorMsg = "something went wrong with details"
	vm.Heap.Alloc(errObj)

	boundObj := NewObj(&vm.Realm.FunctionProto, KindBound)
	boundObj.Bound = &BoundFunc{Target: UndefValue(), This: NullValue(), Args: []Value{NumValue(1), NumValue(2), NumValue(3)}}
	vm.Heap.Alloc(boundObj)

	taObj := NewObj(&vm.Realm.ObjectProto, KindTypedArray)
	taObj.TypedArr = &TypedArray{Kind: TypedUint8, Buf: sharedBuf, Length: 4096}
	vm.Heap.Alloc(taObj)

	// Attach a host global holding the same SharedBytes buffer to verify deduplication.
	vm.Host.Globals = append(vm.Host.Globals, GlobalBinding{
		Name: "sharedView",
		Value: HostValue{
			Kind:     HostValTypedArray,
			TypedArr: &TypedArray{Kind: TypedUint8, Buf: sharedBuf, Length: 4096},
		},
	})

	seen := make(map[uintptr]struct{})
	stats := MeasureAllocated(vm, seen)
	if stats.HeapPayload < 4096 {
		t.Fatalf("expected HeapPayload to include 4096-byte TypedArray + rich objects, got %d", stats.HeapPayload)
	}
	if stats.Host >= 4096 {
		t.Fatalf("expected shared TypedArray buffer in Host global to be deduplicated, got Host=%d", stats.Host)
	}
}

func TestSaturatingHelpersAndHashTableSizing(t *testing.T) {
	// Multiplication saturates on overflow and short-circuits on zero.
	if got := saturatingMul(math.MaxUint64, 2); got != math.MaxUint64 {
		t.Fatalf("expected saturated product, got %d", got)
	}
	if saturatingMul(0, 7) != 0 || saturatingMul(7, 0) != 0 || saturatingMul(6, 7) != 42 {
		t.Fatal("unexpected saturatingMul result for small operands")
	}

	// Empty tables cost nothing; tiny tables round up to four buckets of entry+1 bytes.
	if HashTableBytes(16, 0) != 0 || HashTableBytes(16, -3) != 0 {
		t.Fatal("expected zero bytes for empty hash tables")
	}
	if got := HashTableBytes(8, 1); got != 4*9 {
		t.Fatalf("expected 36 bytes for single-entry table, got %d", got)
	}
	if got := HashTableBytes(8, 100); got != 128*9 {
		t.Fatalf("expected 128 buckets for 100 entries, got %d bytes", got)
	}

	// nextPowerOfTwo handles 0/1, exact powers, rounding, and saturation.
	cases := map[uint64]uint64{0: 1, 1: 1, 2: 2, 5: 8, 64: 64, 1<<63 + 1: math.MaxUint64}
	for in, want := range cases {
		if got := nextPowerOfTwo(in); got != want {
			t.Fatalf("nextPowerOfTwo(%d) = %d, want %d", in, got, want)
		}
	}
}

func TestHostValueBytesCoversAllKinds(t *testing.T) {
	// Each heap-bearing HostValue kind must report a positive size; scalars report zero.
	seen := make(map[uintptr]struct{})
	leaf := HostStringVal("leaf")
	cause := HostStringVal("cause")
	failure := &HostFailure{Kind: "Limit", Message: NewHostString("too much"), Suggestions: []HostString{NewHostStringUTF16([]uint16{0xd800})}}
	nonEmpty := []HostValue{
		HostStringVal("hello"),
		{Kind: HostValString, Str: NewHostStringUTF16([]uint16{0xd800, 0x61})},
		{Kind: HostValArray, Array: []*HostValue{&leaf, nil}},
		{Kind: HostValObject, Object: []HostField{{Key: NewHostString("k"), Val: leaf}}},
		{Kind: HostValMap, Map: []HostMapEntry{{Key: leaf, Val: leaf}}},
		{Kind: HostValSet, Set: []HostValue{leaf}},
		{Kind: HostValError, Err: &HostError{Name: NewHostString("Error"), Message: NewHostString("m"), Cause: &cause, Fields: []HostField{{Key: NewHostString("code"), Val: leaf}}}},
		LocatedHostError("RangeError", "bad"),
		{Kind: HostValFailure, Failure: failure},
		{Kind: HostValRegExp, RegExpSource: NewHostString("a+"), RegExpFlags: "g"},
		{Kind: HostValURL, URLHref: "https://example.com"},
		{Kind: HostValSearchParams, Pairs: [][2]string{{"a", "1"}}},
		{Kind: HostValHeaders, Pairs: [][2]string{{"x", "y"}}},
		{Kind: HostValBytes, Bytes: []byte{1, 2, 3}},
		{Kind: HostValBuffer, Bytes: []byte{4, 5}},
		{Kind: HostValTypedArray, TypedArr: &TypedArray{Kind: TypedUint8, Buf: NewSharedBytes([]byte{1, 2})}},
	}
	for i := range nonEmpty {
		if hostValueBytes(&nonEmpty[i], seen) == 0 {
			t.Fatalf("expected nonzero bytes for host value kind %d", nonEmpty[i].Kind)
		}
	}
	zero := []HostValue{
		HostUndefined(), HostNull(), HostBool(true), HostNumber(1),
		{Kind: HostValError}, {Kind: HostValFailure}, {Kind: HostValTypedArray},
		{Kind: HostValFunction, Fn: &HostFunction{Name: "f"}}, {Kind: HostValFunctionMarker}, {Kind: HostValInterrupt},
	}
	for i := range zero {
		if got := hostValueBytes(&zero[i], seen); got != 0 {
			t.Fatalf("expected zero bytes for host value kind %d, got %d", zero[i].Kind, got)
		}
	}
	if hostValueBytes(nil, seen) != 0 {
		t.Fatal("expected zero bytes for nil host value")
	}

	// The same shared buffer is charged only once per seen set.
	buf := NewSharedBytes(make([]byte, 256))
	ta := HostValue{Kind: HostValTypedArray, TypedArr: &TypedArray{Kind: TypedUint8, Buf: buf}}
	if hostValueBytes(&ta, seen) == 0 || hostValueBytes(&ta, seen) != 0 {
		t.Fatal("expected shared buffer to be charged exactly once")
	}
	if sharedBytesSize(nil, seen) != 0 || markSeen(seen, 0) {
		t.Fatal("expected nil buffers and zero addresses to be ignored")
	}
}

func TestDataAndSettlementBytes(t *testing.T) {
	// Data strings, arrays, and objects contribute their backing allocations.
	if dataBytes(nil) != 0 || dataBytes(&Data{Kind: DataNumber, Num: 1}) != 0 {
		t.Fatal("expected scalar/nil data to be free")
	}
	str := Data{Kind: DataString, Str: NewHostString("abcd")}
	if got := dataBytes(&str); got != 4 {
		t.Fatalf("expected 4 bytes for string data, got %d", got)
	}
	arr := Data{Kind: DataArray, Array: []Data{str, str}}
	if dataBytes(&arr) <= 8 {
		t.Fatal("expected array data to include slice backing")
	}
	obj := Data{Kind: DataObject, Object: []DataField{{Key: NewHostString("key"), Val: arr}}}
	if dataBytes(&obj) <= dataBytes(&arr) {
		t.Fatal("expected object data to include key and nested array")
	}

	// Every settlement kind is accounted for, including nil payloads.
	seen := make(map[uintptr]struct{})
	failure := &HostFailure{Kind: "k", Message: NewHostString("msg")}
	cases := []struct {
		s    *Settlement
		zero bool
	}{
		{nil, true},
		{&Settlement{Kind: SettlementUndefined}, true},
		{&Settlement{Kind: SettlementInterrupted}, true},
		{&Settlement{Kind: SettlementFailure}, true},
		{&Settlement{Kind: SettlementFailure, Failure: failure}, false},
		{&Settlement{Kind: SettlementHost}, true},
		{&Settlement{Kind: SettlementHost, Host: &Settled{Label: "l", Owner: "o", Result: HostStringVal("r")}}, false},
		{&Settlement{Kind: SettlementLost, LostMsg: "lost"}, false},
	}
	for i, c := range cases {
		if got := settlementBytes(c.s, seen); (got == 0) != c.zero {
			t.Fatalf("case %d: unexpected settlement bytes %d", i, got)
		}
	}
}

func TestFramesCoroutinesAndObjectPayloads(t *testing.T) {
	// Frames and saved frames include their dynamic slices.
	if frameBytes(nil) != 0 || savedFrameBytes(nil) != 0 {
		t.Fatal("expected nil frames to be free")
	}
	f := &Frame{Upvals: make([]uint32, 8)}
	if frameBytes(f) <= 32 {
		t.Fatal("expected frame bytes to include upvalues")
	}
	sf := &SavedFrame{Frame: f, Stack: make([]Value, 4)}
	if savedFrameBytes(sf) <= frameBytes(f) {
		t.Fatal("expected saved frame bytes to include frame and stack")
	}

	// Kind-specific payloads are charged beyond the base property table.
	seen := make(map[uintptr]struct{})
	objs := []Obj{
		{Kind: KindArray, Array: make([]Value, 4)},
		{Kind: KindClosure, Closure: &Closure{Upvals: make([]uint32, 2)}},
		{Kind: KindSet, Map: &OrderedMap{Entries: make([]OrderedEntry, 2)}},
		{Kind: KindRegExp, RegExp: &RegExpData{Source: "x", Flags: "g"}},
		{Kind: KindURL, URLHref: "u"},
		{Kind: KindHeaders, Headers: [][2]string{{"a", "b"}}},
		{Kind: KindTypedArray, TypedArr: &TypedArray{Buf: NewSharedBytes([]byte{1})}},
		{Kind: KindArrayBuffer, ArrayBuf: make([]byte, 16)},
		{Kind: KindError, ErrorName: "E"},
		{Kind: KindBound, Bound: &BoundFunc{Args: make([]Value, 1)}},
		{Kind: KindPromise, Promise: &PromiseData{Reactions: make([]Reaction, 1), Thrown: &Thrown{Trace: "at x"}}},
		{Kind: KindPromise, Promise: &PromiseData{}},
		{Kind: KindGenerator, Generator: &GenState{Frame: sf}},
		{Kind: KindBigIntObj, BigIntHex: "ff"},
	}
	for i := range objs {
		if objPayloadBytes(&objs[i], seen) == 0 {
			t.Fatalf("expected nonzero payload for object kind %d", objs[i].Kind)
		}
	}
	for _, kind := range []ObjKind{KindPlain, KindClosure, KindMap, KindRegExp, KindTypedArray, KindBound, KindPromise, KindGenerator} {
		o := Obj{Kind: kind}
		if got := objPayloadBytes(&o, seen); got != 0 {
			t.Fatalf("expected zero payload for empty kind %d, got %d", kind, got)
		}
	}
	gen := Obj{Kind: KindGenerator, Generator: &GenState{}}
	if objPayloadBytes(&gen, seen) == 0 {
		t.Fatal("expected generator state header to be charged")
	}

	// VM tables include frames, spare frames, and coroutine saved frames.
	vm := NewVM(BareRunHost(), Limits{}, FreshStrings())
	before := measureVMTables(vm, seen)
	vm.Frames = []*Frame{f, nil}
	vm.SpareFrames = []*Frame{{}}
	vm.Coroutines = []Coroutine{{ID: 1, Saved: sf}, {ID: 2}}
	vm.FreeCoroutines = []uint32{3}
	if measureVMTables(vm, seen) <= before {
		t.Fatal("expected frames and coroutines to grow VM tables")
	}
	if atomsBytes(nil) != 0 {
		t.Fatal("expected nil atoms table to be free")
	}
}

func TestHostBytesAccountsForCallsRestartsAndMetadata(t *testing.T) {
	// A VM without a host has no host allocations.
	seen := make(map[uintptr]struct{})
	vm := NewVM(BareRunHost(), Limits{}, FreshStrings())
	vm.Host = nil
	if hostBytes(vm, seen) != 0 {
		t.Fatal("expected zero host bytes for nil host")
	}

	// Each host table contributes to the host category.
	vm.Host = BareRunHost()
	base := hostBytes(vm, seen)
	durable := Data{Kind: DataString, Str: NewHostString(strings.Repeat("d", 100))}
	steps := []func(h *RunHost){
		func(h *RunHost) { h.Functions = []FnEntry{{Label: "fetch", Owner: "net"}} },
		func(h *RunHost) {
			h.Calls = []*InFlight{nil, {Call: 1, Label: "c", Key: "k", Args: []HostValue{HostStringVal("arg")}, DurableData: &durable}}
		},
		func(h *RunHost) {
			h.Restarts = []Restart{{Call: 2, Label: "r", Key: "k", Args: []HostValue{HostStringVal("arg")}, DurableData: &durable}}
		},
		func(h *RunHost) { h.LocalFns = []any{1, 2} },
		func(h *RunHost) { h.HostData["state"] = 1 },
		func(h *RunHost) {
			h.Run.SetMetadata(Data{Kind: DataObject, Object: []DataField{{Key: NewHostString("tenant"), Val: durable}}})
		},
	}
	prev := base
	for i, step := range steps {
		step(vm.Host)
		got := hostBytes(vm, seen)
		if got <= prev {
			t.Fatalf("step %d: expected host bytes to grow beyond %d, got %d", i, prev, got)
		}
		prev = got
	}

	// A host without a Run still measures its tables.
	vm.Host.Run = nil
	if hostBytes(vm, seen) == 0 {
		t.Fatal("expected host bytes without run metadata")
	}
}

func TestVMTablesAndLoadedCodeDedupAcrossVMs(t *testing.T) {
	// Populate templates, jobs, inbox, logs, BigInts, and loaded code tables.
	shared := &ModuleSource{Name: "lib.js", Code: strings.Repeat("x", 512)}
	populate := func() *VM {
		vm := NewVM(BareRunHost(), Limits{}, FreshStrings())
		vm.Templates = []TemplateSite{{Cooked: []string{"a"}, Raw: []string{"a"}}}
		vm.Jobs = []Job{{Args: make([]Value, 3)}}
		vm.Inbox = []InboxEntry{{Settlement: Settlement{Kind: SettlementLost, LostMsg: "gone"}}}
		vm.Logs = []string{"line one", "line two"}
		vm.BigInts = BigIntIntern{Values: []string{"ffff"}}
		vm.Code = "main();"
		vm.LoadedCode = &LoadedCodeState{Sources: []*ModuleSource{shared, nil}, Loads: []uint32{0}}
		return vm
	}
	empty := NewVM(BareRunHost(), Limits{}, FreshStrings())
	one, two := populate(), populate()

	seen := make(map[uintptr]struct{})
	emptyTables := MeasureAllocated(empty, seen).VMTables
	first := MeasureAllocated(one, seen).VMTables
	second := MeasureAllocated(two, seen).VMTables
	if first <= emptyTables {
		t.Fatalf("expected populated tables to exceed empty VM: %d <= %d", first, emptyTables)
	}
	if first-second < 512 {
		t.Fatalf("expected shared module source to be charged once: first=%d second=%d", first, second)
	}
	if loadedCodeBytes(nil, seen) != 0 {
		t.Fatal("expected nil loaded code to be free")
	}
}

func TestMeasureProtosOwnedSharedAndDuplicates(t *testing.T) {
	// Duplicate and nil prototypes are skipped; prototypes without metadata are body-only.
	meta := &ProtoMeta{Name: "fn", Source: strings.Repeat("s", 64)}
	p := &FuncProto{Code: make([]Op, 4), Meta: meta}
	bare := &FuncProto{Code: make([]Op, 2)}
	vm := NewVM(BareRunHost(), Limits{}, FreshStrings())
	vm.Protos = []*FuncProto{p, p, nil, bare}
	vm.NativeProto = nil

	seen := make(map[uintptr]struct{})
	owned, shared := measureProtos(vm, seen)
	want := SliceBytes(vm.Protos) + protoBodyBytes(p) + protoMetaBytes(meta) + protoBodyBytes(bare)
	if owned != want || shared != 0 {
		t.Fatalf("expected owned=%d shared=0, got owned=%d shared=%d", want, owned, shared)
	}
	if protoBodyBytes(nil) != 0 || protoMetaBytes(nil) != 0 {
		t.Fatal("expected nil prototypes and metadata to be free")
	}

	// Metadata already charged as shared is attributed to shared, not owned, in a later VM.
	other := NewVM(BareRunHost(), Limits{}, FreshStrings())
	other.NativeProto = nil
	other.Protos = []*FuncProto{{Meta: meta}}
	seen[uintptr(unsafe.Pointer(meta))] = struct{}{}
	owned2, shared2 := measureProtos(other, seen)
	if shared2 != 0 || owned2 != SliceBytes(other.Protos)+protoBodyBytes(other.Protos[0]) {
		t.Fatalf("expected already-seen metadata to be skipped, got owned=%d shared=%d", owned2, shared2)
	}

	// Boot prototypes without metadata are still deduplicated as shared bodies.
	img, diag := BuildBootImage([]CompiledModule{{Name: "b.js", Program: &Program{Protos: []*FuncProto{bare, nil}}}})
	if diag != nil {
		t.Fatalf("unexpected diagnostic: %v", diag)
	}
	bootVM := img.NewVM(nil, Limits{})
	_, sharedBoot := measureProtos(bootVM, make(map[uintptr]struct{}))
	if sharedBoot != protoBodyBytes(bare) {
		t.Fatalf("expected shared boot body bytes %d, got %d", protoBodyBytes(bare), sharedBoot)
	}
}
