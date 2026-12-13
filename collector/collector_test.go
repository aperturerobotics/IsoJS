package collector

import (
	"os"
	"slices"
	"testing"
	"unsafe"
)

// pushN returns a heap built with WithCapacity(capacity) holding n empty objects.
func pushN(capacity, n int) *Heap {
	h := WithCapacity(capacity)
	for range n {
		h.Push(Obj{})
	}
	return h
}

// freeSet returns an isFree predicate reporting membership in ids.
func freeSet(ids ...int) func(int) bool {
	set := make(map[int]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return func(i int) bool { return set[i] }
}

// withStress forces stress mode on or off for the duration of a test.
func withStress(t *testing.T, on bool) {
	t.Helper()
	SetStressForTest(&on)
	t.Cleanup(func() { SetStressForTest(nil) })
}

// --- Heap construction and growth ---

func TestWithCapacityClamps(t *testing.T) {
	tests := []struct{ n, want int }{{-5, 0}, {0, 0}, {34, 34}, {HeapChunk * 3, HeapChunk}}
	for _, tc := range tests {
		h := WithCapacity(tc.n)
		if got := cap(h.chunks[0]); got != tc.want {
			t.Errorf("WithCapacity(%d) first chunk cap = %d, want %d", tc.n, got, tc.want)
		}
		if h.Len() != 0 || h.ChunkCount() != 1 {
			t.Errorf("WithCapacity(%d): Len=%d ChunkCount=%d, want 0 and 1", tc.n, h.Len(), h.ChunkCount())
		}
	}
}

func TestPushGrowsFirstChunkThenAllocatesChunks(t *testing.T) {
	h := WithCapacity(0)
	h.Push(Obj{})
	if got := cap(h.chunks[0]); got != 16 {
		t.Fatalf("first growth cap = %d, want 16", got)
	}
	for range 16 {
		h.Push(Obj{})
	}
	if got := cap(h.chunks[0]); got != 32 {
		t.Fatalf("second growth cap = %d, want 32", got)
	}
	for h.Len() < HeapChunk {
		h.Push(Obj{})
	}
	if h.ChunkCount() != 1 || cap(h.chunks[0]) != HeapChunk {
		t.Fatalf("full first chunk: count=%d cap=%d", h.ChunkCount(), cap(h.chunks[0]))
	}
	h.Push(Obj{Kind: KindStorage})
	h.Push(Obj{})
	if h.ChunkCount() != 2 || h.Len() != HeapChunk+2 {
		t.Fatalf("after overflow: count=%d len=%d", h.ChunkCount(), h.Len())
	}
	if cap(h.chunks[1]) != HeapChunk {
		t.Fatalf("second chunk cap = %d, want %d", cap(h.chunks[1]), HeapChunk)
	}
	if h.Get(HeapChunk).Kind != KindStorage {
		t.Fatal("Get across chunk boundary returned wrong object")
	}
}

func TestPushSlowWithoutChunks(t *testing.T) {
	h := &Heap{}
	h.Push(Obj{Kind: KindWeakSet})
	if h.Len() != 1 || h.ChunkCount() != 1 || cap(h.chunks[0]) != HeapChunk {
		t.Fatalf("Push on empty Heap: len=%d chunks=%d", h.Len(), h.ChunkCount())
	}
}

func TestIterAndOwnedObjs(t *testing.T) {
	base := pushN(4, 3)
	for i := range 3 {
		base.GetMut(i).Storage = []byte{byte(i)}
	}
	h := base.CloneBase()
	h.Push(Obj{Storage: []byte{9}})

	var all []byte
	for o := range h.Iter() {
		all = append(all, o.Storage[0])
	}
	if !slices.Equal(all, []byte{0, 1, 2, 9}) {
		t.Fatalf("Iter = %v", all)
	}

	// Early break stops in both the base and the chunk segments.
	n := 0
	for range h.Iter() {
		n++
		break
	}
	if n != 1 {
		t.Fatalf("Iter early break visited %d", n)
	}
	n = 0
	for o := range h.Iter() {
		n++
		if o.Storage[0] == 9 {
			break
		}
	}
	if n != 4 {
		t.Fatalf("Iter break in chunk visited %d", n)
	}

	// Shared base objects are not owned; an owned base is.
	var owned []byte
	for o := range h.OwnedObjs() {
		owned = append(owned, o.Storage[0])
	}
	if !slices.Equal(owned, []byte{9}) {
		t.Fatalf("OwnedObjs with shared base = %v", owned)
	}
	h.GetMut(0)
	owned = owned[:0]
	for o := range h.OwnedObjs() {
		owned = append(owned, o.Storage[0])
	}
	if !slices.Equal(owned, []byte{0, 1, 2, 9}) {
		t.Fatalf("OwnedObjs with owned base = %v", owned)
	}
	n = 0
	for range h.OwnedObjs() {
		n++
		break
	}
	if n != 1 {
		t.Fatalf("OwnedObjs early break in base visited %d", n)
	}
	n = 0
	for o := range h.OwnedObjs() {
		n++
		if o.Storage[0] == 9 {
			break
		}
	}
	if n != 4 {
		t.Fatalf("OwnedObjs break in chunk visited %d", n)
	}
}

// --- Copy-on-write base ---

func TestCloneBaseCopyOnWrite(t *testing.T) {
	src := pushN(4, 2)
	src.GetMut(0).Props = []Prop{{Key: 1, Val: UndefValue()}}
	src.GetMut(1).Kind = KindStorage
	src.GetMut(1).Storage = []byte("ab")

	h := src.CloneBase()
	if h.Len() != 2 || h.Get(0) != &src.chunks[0][0] {
		t.Fatal("CloneBase must share the source chunk until written")
	}
	sharedBytes := h.ChunkSlabBytes()

	// GetMut materializes a private copy of the base.
	h.GetMut(0).Props[0].Key = 7
	if src.Get(0).Props[0].Key != 1 {
		t.Fatal("GetMut on clone mutated the source base")
	}
	if h.baseShared != nil || len(h.baseOwn) != 2 {
		t.Fatal("GetMut did not take ownership of the base")
	}
	if h.ChunkSlabBytes() <= sharedBytes {
		t.Fatal("owned base must count toward ChunkSlabBytes")
	}

	// Put and BytesOf on fresh clones are isolated as well.
	h2 := src.CloneBase()
	h2.Put(0, Obj{Kind: KindWeakMap})
	if src.Get(0).Kind != KindOrdinary || h2.Get(0).Kind != KindWeakMap {
		t.Fatal("Put on clone leaked into source")
	}
	h3 := src.CloneBase()
	b := h3.BytesOf(1)
	(*b)[0] = 'z'
	if string(src.Get(1).Storage) != "ab" || string(h3.Get(1).Storage) != "zb" {
		t.Fatal("BytesOf on clone leaked into source")
	}

	// New objects go after the base.
	h3.Push(Obj{Kind: KindWeakSet})
	if h3.Len() != 3 || h3.Get(2).Kind != KindWeakSet {
		t.Fatal("Push after base landed in the wrong slot")
	}
}

func TestCloneBasePanicsOnMultiChunk(t *testing.T) {
	h := pushN(0, HeapChunk+1)
	defer func() {
		if recover() == nil {
			t.Fatal("CloneBase on multi-chunk heap did not panic")
		}
	}()
	h.CloneBase()
}

func TestFlattenAndFromBoot(t *testing.T) {
	src := pushN(0, 3)
	src.GetMut(0).Elements = []Value{ObjValue(1)}
	src.GetMut(2).Storage = []byte{1}
	flat, err := src.FlattenForBoot()
	if err != nil || len(flat) != 3 {
		t.Fatalf("FlattenForBoot = %d objs, err %v", len(flat), err)
	}
	flat[0].Elements[0] = UndefValue()
	if src.Get(0).Elements[0] != ObjValue(1) {
		t.Fatal("FlattenForBoot returned aliased storage")
	}

	h, err := FromBoot(flat, true)
	if err != nil {
		t.Fatal(err)
	}
	if h.Len() != 3 || !h.WeakEnabled || h.baseOwn == nil || h.baseShared != nil {
		t.Fatalf("FromBoot: len=%d weak=%v", h.Len(), h.WeakEnabled)
	}
	flat[2].Storage[0] = 42
	if h.Get(2).Storage[0] != 1 {
		t.Fatal("FromBoot aliased the boot slice")
	}
	if h.ChunkSlabBytes() < sliceBytes(h.baseOwn) {
		t.Fatal("owned boot base missing from ChunkSlabBytes")
	}

	empty, err := FromBoot(nil, false)
	if err != nil || empty.Len() != 0 {
		t.Fatalf("FromBoot(nil) len=%d err=%v", empty.Len(), err)
	}
	if out, err := empty.FlattenForBoot(); err != nil || len(out) != 0 {
		t.Fatalf("FlattenForBoot on empty heap = %v, %v", out, err)
	}
}

func TestBytesOf(t *testing.T) {
	h := pushN(0, 2)
	h.Put(1, Obj{Kind: KindStorage, Storage: []byte("hi")})
	if h.BytesOf(0) != nil {
		t.Fatal("BytesOf on non-storage object must be nil")
	}
	if h.BytesOf(5) != nil {
		t.Fatal("BytesOf out of range must be nil")
	}
	p := h.BytesOf(1)
	*p = append(*p, '!')
	if string(h.Get(1).Storage) != "hi!" {
		t.Fatalf("BytesOf write = %q", h.Get(1).Storage)
	}
}

func TestByteAccounting(t *testing.T) {
	h := pushN(0, HeapChunk+1)
	objSize := int(unsafe.Sizeof(Obj{}))
	want := sliceBytes(h.chunks) + 2*HeapChunk*objSize
	if got := h.ChunkSlabBytes(); got != want {
		t.Fatalf("ChunkSlabBytes = %d, want %d", got, want)
	}
	if h.MarksBytes() != 0 {
		t.Fatal("MarksBytes must be 0 before marking")
	}
	h.marks.color = make([]uint8, 10)
	h.marks.grey = make([]Id, 0, 4)
	h.marks.pending = make([]Ref, 0, 2)
	want = 10 + 4*4 + 2*int(unsafe.Sizeof(Ref{}))
	if got := h.MarksBytes(); got != want {
		t.Fatalf("MarksBytes = %d, want %d", got, want)
	}
}

// --- Containment ---

func TestContainment(t *testing.T) {
	src := pushN(4, 2)
	h := src.CloneBase()
	for range 3 {
		h.Push(Obj{})
	}
	if !h.IsContained(0) || !h.IsContained(1) {
		t.Fatal("base objects must always be contained")
	}
	if h.IsContained(2) {
		t.Fatal("fresh object reported contained")
	}

	h.MarkContainedID(0)  // base: ignored
	h.MarkContainedID(99) // out of range: ignored
	h.MarkContainedID(2)
	if !h.IsContained(2) || src.Get(0).Contained {
		t.Fatal("MarkContainedID wrong target")
	}
	if h.baseShared == nil {
		t.Fatal("MarkContainedID must not clone the shared base")
	}

	h.MarkContained(StrValue(3)) // non-object: ignored
	if h.IsContained(3) {
		t.Fatal("MarkContained marked a string value")
	}
	h.MarkContained(ObjValue(3))
	if !h.IsContained(3) {
		t.Fatal("MarkContained missed an object value")
	}

	h.MarkContainedSlice([]Value{ObjValue(0), ObjValue(4), StrValue(2), ObjValue(77)})
	if !h.IsContained(4) {
		t.Fatal("MarkContainedSlice missed an object value")
	}

	h2 := pushN(0, 3)
	h2.MarkAllContained()
	for i := range 3 {
		if !h2.IsContained(Id(i)) {
			t.Fatalf("MarkAllContained missed %d", i)
		}
	}
}

// --- Tail dropping ---

func TestDropFreeTail(t *testing.T) {
	h := pushN(0, HeapChunk+10)
	h.marks.color = make([]uint8, h.Len())

	if n := h.dropFreeTail(h.Len()); n != 0 {
		t.Fatalf("dropFreeTail at len dropped %d", n)
	}

	// Whole trailing chunk goes first, at most one chunk per call.
	if n := h.dropFreeTail(100); n != 10 {
		t.Fatalf("chunk drop = %d, want 10", n)
	}
	if h.ChunkCount() != 1 || h.Len() != HeapChunk || len(h.marks.color) != HeapChunk {
		t.Fatalf("after chunk drop: chunks=%d len=%d colors=%d", h.ChunkCount(), h.Len(), len(h.marks.color))
	}

	// Partial tail clear of the last chunk.
	h.Put(HeapChunk-1, Obj{Storage: []byte{1}})
	if n := h.dropFreeTail(100); n != HeapChunk-100 {
		t.Fatalf("partial drop = %d", n)
	}
	if h.Len() != 100 || len(h.chunks[0]) != 100 || len(h.marks.color) != 100 {
		t.Fatalf("after partial drop: len=%d", h.Len())
	}
	if h.chunks[0][:HeapChunk][HeapChunk-1].Storage != nil {
		t.Fatal("dropped slots were not cleared")
	}

	// A partial drop within a later chunk keeps the chunk.
	h = pushN(0, HeapChunk+10)
	if n := h.dropFreeTail(HeapChunk + 4); n != 6 || h.ChunkCount() != 2 {
		t.Fatalf("partial drop in second chunk = %d, chunks=%d", n, h.ChunkCount())
	}
}

func TestDropFreeTailClampsToBase(t *testing.T) {
	boot := make([]Obj, 5)
	h, _ := FromBoot(boot, false)
	for range 3 {
		h.Push(Obj{})
	}
	if n := h.dropFreeTail(0); n != 3 {
		t.Fatalf("dropFreeTail clamped = %d, want 3", n)
	}
	if h.Len() != 5 {
		t.Fatalf("Len = %d, want 5", h.Len())
	}
	if n := h.dropFreeTail(0); n != 0 {
		t.Fatalf("dropping into base = %d, want 0", n)
	}
}

// --- Write barrier ---

func TestBarrier(t *testing.T) {
	proto := Id(3)
	h := pushN(0, 5)
	h.Put(0, Obj{
		Proto:     &proto,
		Props:     []Prop{{Key: 5, Val: ObjValue(1)}},
		Elements:  []Value{StrValue(2), ObjValue(2), ObjValue(40)},
		ExtraRefs: []Ref{CellRef(8)},
	})
	h.marks.color = []uint8{ColorWhite, ColorWhite, ColorBlack, ColorWhite, ColorGrey}
	h.Marking = true
	h.WeakEnabled = true

	h.GetMut(0)
	if h.marks.color[0] != ColorBlack {
		t.Fatal("barrier did not blacken the mutated object")
	}
	if !slices.Equal(h.marks.grey, []Id{0, 3, 1}) {
		t.Fatalf("grey = %v, want [0 3 1]", h.marks.grey)
	}
	if h.marks.color[1] != ColorGrey || h.marks.color[3] != ColorGrey || h.marks.color[2] != ColorBlack {
		t.Fatalf("colors = %v", h.marks.color)
	}
	wantPending := []Ref{CellRef(8), AtomRef(5), StrRef(2)}
	if !slices.Equal(h.marks.pending, wantPending) {
		t.Fatalf("pending = %v, want %v", h.marks.pending, wantPending)
	}

	// Black objects and out-of-range slots are ignored.
	h.GetMut(0)
	h.GetMut(2)
	h.barrier(100)
	if len(h.marks.grey) != 3 {
		t.Fatalf("repeat barrier changed grey: %v", h.marks.grey)
	}

	// Grey objects blacken without being re-queued.
	h.GetMut(4)
	if h.marks.color[4] != ColorBlack || len(h.marks.grey) != 3 {
		t.Fatal("grey object barrier mis-handled")
	}

	// Without weak tables a white object is blackened but not queued.
	h2 := pushN(0, 2)
	h2.Put(0, Obj{Elements: []Value{ObjValue(1)}})
	h2.marks.color = make([]uint8, 2)
	h2.Marking = true
	h2.GetMut(0)
	if !slices.Equal(h2.marks.grey, []Id{1}) {
		t.Fatalf("non-weak barrier grey = %v", h2.marks.grey)
	}

	// No barrier runs when not marking.
	h3 := pushN(0, 1)
	h3.marks.color = make([]uint8, 1)
	h3.GetMut(0)
	if h3.marks.color[0] != ColorWhite {
		t.Fatal("barrier ran while not marking")
	}
}

// --- Weak sweeping ---

// weakHeap builds a heap whose object 0 is a black WeakMap keyed by objects 1..n.
func weakHeap(n int, live func(i int) bool) (*Heap, *Weak) {
	h := pushN(0, n+1)
	o := NewObj(nil, KindWeakMap)
	h.Put(0, o)
	h.marks.color = make([]uint8, n+1)
	h.marks.color[0] = ColorBlack
	for i := 1; i <= n; i++ {
		o.Weak.Set(Id(i), ObjValue(Id(i)))
		if live(i) {
			h.marks.color[i] = ColorBlack
		}
	}
	return h, &Weak{tables: []Id{0}}
}

func TestSweepWeakDeletesDeadKeysAndCompacts(t *testing.T) {
	h, w := weakHeap(3, func(i int) bool { return i == 2 })
	if !h.sweepWeak(w, 1000) {
		t.Fatal("sweepWeak did not finish")
	}
	tbl := h.Get(0).Weak
	if tbl.Live != 1 || len(tbl.Entries) != 1 || tbl.Entries[0].Key != 2 {
		t.Fatalf("after sweep: live=%d entries=%v", tbl.Live, tbl.Entries)
	}
	if v, ok := tbl.Get(2); !ok || v != ObjValue(2) {
		t.Fatal("surviving key lost after compaction")
	}
	if _, ok := tbl.Get(1); ok {
		t.Fatal("dead key survived")
	}
	if !w.done() {
		t.Fatal("Weak not done after full sweep")
	}
}

func TestSweepWeakBudgetedResume(t *testing.T) {
	h, w := weakHeap(4, func(i int) bool { return i%2 == 0 })
	if h.sweepWeak(w, 1) {
		t.Fatal("sweepWeak finished within a budget of 1")
	}
	if w.atTable != 0 || w.atPos != 1 {
		t.Fatalf("resume cursor = (%d, %d), want (0, 1)", w.atTable, w.atPos)
	}
	for !h.sweepWeak(w, 1) {
	}
	if tbl := h.Get(0).Weak; tbl.Live != 2 {
		t.Fatalf("live after resumed sweep = %d, want 2", tbl.Live)
	}
}

func TestSweepWeakSkipsUnreachedAndNonWeak(t *testing.T) {
	h, _ := weakHeap(1, func(int) bool { return false })
	h.Push(Obj{}) // id 2: black but not a weak table
	h.marks.color = append(h.marks.color, ColorBlack)
	h.marks.color[0] = ColorWhite // table itself unreachable
	w := &Weak{tables: []Id{0, 2, 50}}
	if !h.sweepWeak(w, 1000) {
		t.Fatal("sweepWeak did not finish")
	}
	if h.Get(0).Weak.Live != 1 {
		t.Fatal("unreached table must not be swept")
	}
}

func TestSweepWeakStress(t *testing.T) {
	withStress(t, true)
	h, w := weakHeap(7, func(i int) bool { return i == 7 })
	if !h.sweepWeak(w, 1000) {
		t.Fatal("stress sweep did not finish")
	}
	if tbl := h.Get(0).Weak; tbl.Live != 1 || len(tbl.Entries) != 7 {
		// Compaction in stress mode is limited to StressChunk entries.
		t.Fatalf("stress sweep live=%d entries=%d", tbl.Live, len(tbl.Entries))
	}
}

func TestWeakReleaseAndDone(t *testing.T) {
	w := &Weak{waiting: []uint32{0, 0, 7}, tables: []Id{1}}
	w.release(1)
	w.release(9)
	if len(w.released) != 0 {
		t.Fatal("release of absent waiter enqueued a value")
	}
	w.release(2)
	if !slices.Equal(w.released, []uint32{7}) || w.waiting[2] != 0 {
		t.Fatalf("release: released=%v waiting=%v", w.released, w.waiting)
	}
	if w.done() {
		t.Fatal("done with pending released values")
	}
	w.released = nil
	if w.done() {
		t.Fatal("done with unswept tables")
	}
	w.atTable = 1
	if !w.done() {
		t.Fatal("not done after all tables swept")
	}
}

// --- Gc ---

func TestGcNew(t *testing.T) {
	withStress(t, false)
	g := New()
	if g.Phase() != PhaseIdle || g.ObjLimit != First || g.CellLimit != First || g.trigger != First {
		t.Fatalf("New() = phase %d limits %d/%d", g.Phase(), g.ObjLimit, g.CellLimit)
	}
	if g.FreeLen() != 0 || g.CellFreeLen() != 0 || g.TableBytes() != 0 {
		t.Fatal("fresh Gc must have empty tables")
	}

	on := true
	SetStressForTest(&on)
	if g := New(); g.ObjLimit != 0 {
		t.Fatalf("stress New().ObjLimit = %d, want 0", g.ObjLimit)
	}
}

func TestGcFreeLenAndTableBytes(t *testing.T) {
	g := New()
	g.free = make([]Id, 3, 8)
	g.cellFree = make([]uint32, 2, 4)
	g.cellColor = make([]uint8, 5)
	if g.FreeLen() != 3 || g.CellFreeLen() != 2 {
		t.Fatalf("FreeLen=%d CellFreeLen=%d", g.FreeLen(), g.CellFreeLen())
	}
	base := 8*4 + 4*4 + 5
	if got := g.TableBytes(); got != base {
		t.Fatalf("TableBytes = %d, want %d", got, base)
	}

	// An active trim owns the free count and its scratch table.
	g.trim = &trim{old: make([]Id, 0, 6), free: 11}
	if g.FreeLen() != 11 {
		t.Fatalf("FreeLen with trim = %d, want 11", g.FreeLen())
	}
	withTrim := base + int(unsafe.Sizeof(trim{})) + 6*4
	if got := g.TableBytes(); got != withTrim {
		t.Fatalf("TableBytes with trim = %d, want %d", got, withTrim)
	}

	g.weak = &Weak{
		tables:   make([]Id, 0, 2),
		waiting:  make([]uint32, 0, 3),
		parked:   make([]parkedValue, 0, 1),
		released: make([]uint32, 0, 4),
	}
	withWeak := withTrim + int(unsafe.Sizeof(Weak{})) + 2*4 + 3*4 + int(unsafe.Sizeof(parkedValue{})) + 4*4
	if got := g.TableBytes(); got != withWeak {
		t.Fatalf("TableBytes with weak = %d, want %d", got, withWeak)
	}

	// made only counts while recording.
	g.made = make([]Id, 0, 10)
	if got := g.TableBytes(); got != withWeak {
		t.Fatalf("TableBytes counted made while not recording: %d", got)
	}
	g.recording = true
	if got := g.TableBytes(); got != withWeak+40 {
		t.Fatalf("TableBytes while recording = %d, want %d", got, withWeak+40)
	}
}

func TestRecordMadeNested(t *testing.T) {
	g := New()
	outer, wasOuter := g.RecordMade()
	if outer != nil || wasOuter || !g.recording {
		t.Fatal("first RecordMade must start from a clean state")
	}
	g.made = append(g.made, 1)

	inner, wasInner := g.RecordMade()
	if !wasInner || !slices.Equal(inner, []Id{1}) {
		t.Fatalf("nested RecordMade returned %v, %v", inner, wasInner)
	}
	g.made = append(g.made, 2)
	if got := g.Made(inner, wasInner); !slices.Equal(got, []Id{2}) {
		t.Fatalf("inner Made = %v", got)
	}
	if !g.recording || !slices.Equal(g.made, []Id{1}) {
		t.Fatal("inner Made did not restore the outer recording")
	}
	if got := g.Made(outer, wasOuter); !slices.Equal(got, []Id{1}) {
		t.Fatalf("outer Made = %v", got)
	}
	if g.recording || g.made != nil {
		t.Fatal("outer Made did not stop recording")
	}
}

func TestSuspendOwnership(t *testing.T) {
	g := New()
	if g.OwnsSuspend() {
		t.Fatal("fresh Gc owns suspend")
	}
	g.ownsSuspend = true
	if !g.OwnsSuspend() {
		t.Fatal("OwnsSuspend not reported")
	}
	g.DisownSuspend()
	if g.OwnsSuspend() {
		t.Fatal("DisownSuspend did not release ownership")
	}
}

// --- ListTrim ---

func TestStartListTrim(t *testing.T) {
	free := []uint32{3, 1}
	lt := startListTrim(&free, 10)
	if free != nil {
		t.Fatal("startListTrim did not take the free list")
	}
	if !slices.Equal(lt.old, []uint32{3, 1}) || lt.front != 0 || lt.back != 2 ||
		lt.lo != 10 || lt.hi != 10 || !lt.scanning || lt.free != 2 {
		t.Fatalf("startListTrim = %+v", lt)
	}
}

func TestListTrimTake(t *testing.T) {
	isFree := freeSet(2, 7, 8, 9)
	free := []int{5, 2}
	lt := startListTrim(&free, 10)
	lt.lo, lt.free = 7, 6

	// From old: 5 is no longer free and is skipped; 2 is taken.
	id, ok := lt.take(&free, isFree)
	if !ok || id == 5 {
		t.Fatalf("take from old = %d, %v", id, ok)
	}
	if id != 2 || lt.free != 5 {
		t.Fatalf("take from old = %d (free %d), want 2 (5)", id, lt.free)
	}

	// From the rebuilt free list.
	free = append(free, 4)
	if id, ok := lt.take(&free, isFree); !ok || id != 4 || len(free) != 0 {
		t.Fatalf("take from rebuilt = %d, %v", id, ok)
	}

	// From the bottom of the trailing run.
	for want := 7; want < 10; want++ {
		id, ok := lt.take(&free, isFree)
		if !ok || id != want || lt.scanning {
			t.Fatalf("take from run = %d, %v, want %d", id, ok, want)
		}
	}
	if lt.free != 1 {
		t.Fatalf("free count = %d, want 1", lt.free)
	}

	// Exhausted.
	if _, ok := lt.take(&free, isFree); ok {
		t.Fatal("take succeeded on an exhausted trim")
	}

	// The free count never goes negative.
	lt.free = 0
	free = []int{1}
	lt.take(&free, isFree)
	lt.old, lt.front, lt.back = []int{2}, 0, 1
	lt.take(&free, isFree)
	if lt.free != 0 {
		t.Fatalf("free count underflowed to %d", lt.free)
	}
}

func TestListTrimAdvance(t *testing.T) {
	isFree := freeSet(1, 3, 7, 8, 9)
	free := []uint32{9, 8, 7, 3, 1}
	lt := startListTrim(&free, 10)

	// A tight budget stops scanning part way.
	work := 0
	if lt.advance(&free, 0, 10, &work, 2, isFree) {
		t.Fatal("advance finished within a budget of 2")
	}
	if lt.lo != 8 || !lt.scanning || work != 2 {
		t.Fatalf("budgeted scan lo=%d scanning=%v work=%d", lt.lo, lt.scanning, work)
	}

	// The rest finishes: tail [7, 10) found, low slots rebuilt into free.
	work = 0
	if !lt.advance(&free, 0, 10, &work, 1000, isFree) {
		t.Fatal("advance did not finish")
	}
	if lt.lo != 7 || lt.scanning || lt.old != nil {
		t.Fatalf("advance lo=%d scanning=%v old=%v", lt.lo, lt.scanning, lt.old)
	}
	if !slices.Equal(free, []uint32{1, 3}) {
		t.Fatalf("rebuilt free = %v, want [1 3]", free)
	}
	if want := 1 + 5 + 2*MoveWork; work != want {
		t.Fatalf("work = %d, want %d", work, want)
	}
}

func TestListTrimAdvanceFloorAndDrainBudget(t *testing.T) {
	isFree := freeSet(0, 1, 2, 3, 4)
	free := []int{4, 3, 2, 1, 0}
	lt := startListTrim(&free, 5)
	work := 0
	// Scanning stops at the floor even though lower slots are free.
	if lt.advance(&free, 3, 5, &work, 3, isFree) {
		t.Fatal("advance finished before draining old")
	}
	if lt.lo != 3 || lt.scanning {
		t.Fatalf("floor scan lo=%d scanning=%v", lt.lo, lt.scanning)
	}
	for !lt.advance(&free, 3, 5, &work, work+1, isFree) {
	}
	if !slices.Equal(free, []int{0, 1, 2}) {
		t.Fatalf("free after drain = %v", free)
	}
}

func TestListTrimAdvanceAfterArenaGrowth(t *testing.T) {
	isFree := freeSet(2, 6, 7, 9)
	free := []uint32{2}
	lt := startListTrim(&free, 10)
	lt.lo = 6 // tail [6, 10) was found but not yet truncated

	// The arena grew to 12: the tail is returned to free instead of truncated.
	work := 0
	if lt.advance(&free, 0, 12, &work, 3, isFree) {
		t.Fatal("advance finished within a tight budget")
	}
	if lt.scanning {
		t.Fatal("arena growth must stop scanning")
	}
	work = 0
	if !lt.advance(&free, 0, 12, &work, 1000, isFree) {
		t.Fatal("advance did not finish after growth")
	}
	if lt.hi != lt.lo {
		t.Fatalf("hi=%d lo=%d after growth rebuild", lt.hi, lt.lo)
	}
	slices.Sort(free)
	if !slices.Equal(free, []uint32{2, 6, 7, 9}) {
		t.Fatalf("free after growth = %v", free)
	}
}

// --- Heap trim and auxiliary trim ---

func TestTrimTake(t *testing.T) {
	color := []uint8{ColorWhite, ColorWhite, ColorFree, ColorWhite, ColorWhite, ColorBlack, ColorWhite, ColorWhite, ColorFree, ColorFree}
	tr := &trim{old: []Id{2, 5, 20}, back: 3, lo: 8, hi: 10, scanning: true, free: 5}
	var free []Id

	if id, ok := tr.take(&free, color); !ok || id != 2 {
		t.Fatalf("take from old = %d, %v", id, ok)
	}
	free = append(free, 4)
	if id, ok := tr.take(&free, color); !ok || id != 4 {
		t.Fatalf("take from rebuilt = %d, %v", id, ok)
	}
	if tr.front != 3 {
		t.Fatalf("stale old entries not skipped: front=%d", tr.front)
	}
	for want := Id(8); want < 10; want++ {
		if id, ok := tr.take(&free, color); !ok || id != want || tr.scanning {
			t.Fatalf("take from run = %d, %v", id, ok)
		}
	}
	if id, ok := tr.take(&free, color); ok || id != 0 {
		t.Fatalf("exhausted take = %d, %v", id, ok)
	}
	if tr.free != 1 {
		t.Fatalf("free = %d, want 1", tr.free)
	}
}

func TestAuxTrimHeapBytes(t *testing.T) {
	size := int(unsafe.Sizeof(auxTrim{}))
	tests := []struct {
		name string
		a    auxTrim
		want int
	}{
		{"dropGrow", auxTrim{kind: auxDropGrow}, size},
		{"grow", auxTrim{kind: auxGrow, grow: ListTrim[int]{old: make([]int, 3)}}, size + 3*int(unsafe.Sizeof(int(0)))},
		{"bufs", auxTrim{kind: auxBufs, bufs: ListTrim[StrId]{old: make([]StrId, 4)}}, size + 16},
		{"atoms", auxTrim{kind: auxAtoms, atoms: ListTrim[Atom]{old: make([]Atom, 5)}}, size + 20},
		{"cells", auxTrim{kind: auxCells, cells: ListTrim[uint32]{old: make([]uint32, 6)}}, size + 24},
		{"wtf", auxTrim{kind: auxWtf, wtf: ListTrim[uint32]{old: make([]uint32, 7)}}, size + 28},
		{"shrink", auxTrim{kind: auxShrink, grow: ListTrim[int]{old: make([]int, 9)}}, size},
	}
	for _, tc := range tests {
		if got := tc.a.heapBytes(); got != tc.want {
			t.Errorf("%s heapBytes = %d, want %d", tc.name, got, tc.want)
		}
	}
}

// --- Helpers ---

func TestGrowArena(t *testing.T) {
	tests := []struct{ n, want int }{{0, 64}, {100, 164}, {400, 500}, {ArenaMoveFrom, 2 * ArenaMoveFrom}}
	for _, tc := range tests {
		s := make([]int, tc.n)
		if tc.n > 0 {
			s[tc.n-1] = 7
		}
		before := unsafe.SliceData(s)
		GrowArena(&s)
		if cap(s) != tc.want || len(s) != tc.n {
			t.Errorf("GrowArena(len %d) cap=%d len=%d, want cap %d", tc.n, cap(s), len(s), tc.want)
		}
		if tc.n > 0 && (s[tc.n-1] != 7 || unsafe.SliceData(s) == before) {
			t.Errorf("GrowArena(len %d) did not copy into fresh storage", tc.n)
		}
	}
}

func TestShrinkVec(t *testing.T) {
	if shrinkVecTarget(10, 64) != 64 || shrinkVecTarget(100, 64) != 200 {
		t.Fatal("shrinkVecTarget")
	}
	if !shouldShrinkVec(10, 1000, 64) || shouldShrinkVec(300, 1000, 64) || shouldShrinkVec(10, 60, 64) {
		t.Fatal("shouldShrinkVec")
	}

	// Non-qualifying slices are left alone and report done.
	s := make([]int, 10, 20)
	work, shrunk := 0, false
	if !tryShrinkVec(&s, 64, &work, 100, &shrunk) || cap(s) != 20 || shrunk {
		t.Fatal("tryShrinkVec shrank a non-qualifying slice")
	}

	// Qualifying slice shrinks once per step.
	s = make([]int, 10, 1000)
	s[9] = 3
	if !tryShrinkVec(&s, 64, &work, 100, &shrunk) || cap(s) != 64 || s[9] != 3 || !shrunk || work != 10 {
		t.Fatalf("tryShrinkVec cap=%d work=%d shrunk=%v", cap(s), work, shrunk)
	}
	s2 := make([]int, 0, 1000)
	if tryShrinkVec(&s2, 64, &work, 1000, &shrunk) {
		t.Fatal("tryShrinkVec shrank twice in one step")
	}

	// Budget exhaustion defers, and empty slices charge one work unit.
	work, shrunk = 50, false
	if tryShrinkVec(&s2, 64, &work, 50, &shrunk) {
		t.Fatal("tryShrinkVec ignored the budget")
	}
	work = 0
	if !tryShrinkVec(&s2, 64, &work, 50, &shrunk) || work != 1 || cap(s2) != 64 {
		t.Fatalf("empty shrink work=%d cap=%d", work, cap(s2))
	}
}

func TestShrinkMap(t *testing.T) {
	if shrinkMapTarget(10) != MapShrinkMin || shrinkMapTarget(1000) != 2000 {
		t.Fatal("shrinkMapTarget")
	}
	tests := []struct {
		length, tracked int
		want            bool
	}{
		{100, 2000, true},
		{100, MapShrinkFloor, false},
		{600, 2000, false},
		{300, 1100, false},
	}
	for _, tc := range tests {
		if got := shouldShrinkMap(tc.length, tc.tracked); got != tc.want {
			t.Errorf("shouldShrinkMap(%d, %d) = %v", tc.length, tc.tracked, got)
		}
	}
}

func TestShouldTrimTail(t *testing.T) {
	tests := []struct {
		capacity, length, live, floor, base int
		lastFree                            bool
		want                                bool
	}{
		{1000, 900, 100, 64, 10, true, true},
		{1000, 900, 100, 64, 10, false, false},
		{50, 40, 1, 64, 10, true, false},
		{1000, 900, 300, 64, 10, true, false},
		{1000, 10, 1, 64, 10, true, false},
	}
	for i, tc := range tests {
		if got := shouldTrimTail(tc.capacity, tc.length, tc.live, tc.floor, tc.base, tc.lastFree); got != tc.want {
			t.Errorf("case %d: shouldTrimTail = %v, want %v", i, got, tc.want)
		}
	}
}

func TestReusedColor(t *testing.T) {
	tests := []struct {
		phase   Phase
		id      int
		sweptTo int
		marked  uint8
		want    uint8
	}{
		{PhaseIdle, 5, 0, ColorBlack, ColorWhite},
		{PhaseMark, 5, 0, ColorBlack, ColorBlack},
		{PhaseMark, 5, 0, ColorWhite, ColorWhite},
		{PhaseSweep, 3, 5, ColorBlack, ColorWhite},
		{PhaseSweep, 5, 5, ColorWhite, ColorBlack},
		{Phase(9), 5, 5, ColorBlack, ColorWhite},
	}
	for _, tc := range tests {
		if got := reusedColor(tc.phase, tc.id, tc.sweptTo, tc.marked); got != tc.want {
			t.Errorf("reusedColor(%d, %d, %d, %d) = %d, want %d", tc.phase, tc.id, tc.sweptTo, tc.marked, got, tc.want)
		}
	}
}

func TestShrinkMode(t *testing.T) {
	m := ShrinkCompute
	m.Upgrade(ShrinkFull)
	m.Upgrade(ShrinkIdle)
	if m != ShrinkFull {
		t.Fatalf("Upgrade downgraded to %d", m)
	}
	if ShrinkCompute.AuxFloor() != ArenaShrinkFloor || ShrinkIdle.AuxFloor() != ArenaShrinkFloor || ShrinkFull.AuxFloor() != FullAuxShrinkFloor {
		t.Fatal("AuxFloor")
	}
	tests := []struct {
		m          ShrinkMode
		live, want int
	}{
		{ShrinkCompute, 10, 10 + 2*Floor},
		{ShrinkCompute, 2 * Floor, 2*Floor + 4*Floor},
		{ShrinkIdle, 10, 10 + IdleRoom + HeapChunk},
		{ShrinkIdle, 2 * IdleRoom, 4*IdleRoom + HeapChunk},
		{ShrinkFull, 10, 10 + FullRoom},
		{ShrinkFull, 1000, 1500},
		{ShrinkMode(9), 10, 10},
	}
	for _, tc := range tests {
		if got := tc.m.SparseBudget(tc.live); got != tc.want {
			t.Errorf("SparseBudget(%d, %d) = %d, want %d", tc.m, tc.live, got, tc.want)
		}
	}
}

func TestStressOverride(t *testing.T) {
	t.Cleanup(func() { SetStressForTest(nil) })
	on, off := true, false
	SetStressForTest(&on)
	if !Stress() || FirstLimit() != 0 {
		t.Fatal("forced stress on")
	}
	SetStressForTest(&off)
	if Stress() || FirstLimit() != First {
		t.Fatal("forced stress off")
	}
	SetStressForTest(nil)
	if got, want := Stress(), os.Getenv("ISOJS_GC_STRESS") == "1"; got != want {
		t.Fatalf("env Stress() = %v, want %v", got, want)
	}
}

// --- Obj, refs, and values ---

func TestRefAndValueConstructors(t *testing.T) {
	if (ObjRef(1) != Ref{RefObj, 1}) || (StrRef(2) != Ref{RefStr, 2}) ||
		(AtomRef(3) != Ref{RefAtom, 3}) || (CellRef(4) != Ref{RefCell, 4}) {
		t.Fatal("Ref constructors")
	}
	if (UndefValue() != Value{}) || (ObjValue(1) != Value{Kind: ValueObj, ID: 1}) ||
		(StrValue(2) != Value{Kind: ValueStr, ID: 2}) || (BigValue(3, true) != Value{Kind: ValueBig, ID: 3, OnHeap: true}) {
		t.Fatal("Value constructors")
	}
}

func TestNewObj(t *testing.T) {
	p := Id(4)
	o := NewObj(&p, KindOrdinary)
	p = 9
	if o.Proto == nil || *o.Proto != 4 || o.Weak != nil {
		t.Fatal("NewObj must copy the prototype and skip weak tables for ordinary objects")
	}
	if NewObj(nil, KindWeakMap).Weak == nil || NewObj(nil, KindWeakSet).Weak == nil {
		t.Fatal("weak kinds need a weak table")
	}
	if NewObj(nil, KindStorage).Proto != nil {
		t.Fatal("nil proto must stay nil")
	}
}

func TestObjTraversal(t *testing.T) {
	proto := Id(1)
	o := Obj{
		Proto:     &proto,
		ExtraRefs: []Ref{CellRef(2)},
		Props: []Prop{
			{Key: 3, Val: ObjValue(4)},
			{Key: NoAtom, Val: StrValue(5)},
		},
		Elements: []Value{BigValue(6, true), BigValue(7, false), {Kind: ValueNum, ID: 8}, UndefValue(), ObjValue(9)},
	}
	collect := func(f func(func(Ref))) []Ref {
		var out []Ref
		f(func(r Ref) { out = append(out, r) })
		return out
	}

	if got := collect(o.Head); !slices.Equal(got, []Ref{ObjRef(1), CellRef(2)}) {
		t.Fatalf("Head = %v", got)
	}
	if o.BulkLen() != 7 {
		t.Fatalf("BulkLen = %d", o.BulkLen())
	}
	all := []Ref{AtomRef(3), ObjRef(4), StrRef(5), ObjRef(6), ObjRef(9)}
	if got := collect(func(v func(Ref)) { o.Bulk(0, o.BulkLen(), v) }); !slices.Equal(got, all) {
		t.Fatalf("Bulk(all) = %v", got)
	}
	if got := collect(func(v func(Ref)) { o.Bulk(1, 3, v) }); !slices.Equal(got, []Ref{StrRef(5), ObjRef(6)}) {
		t.Fatalf("Bulk(1, 3) = %v", got)
	}
	if got := collect(func(v func(Ref)) { o.Bulk(0, 1, v) }); !slices.Equal(got, []Ref{AtomRef(3), ObjRef(4)}) {
		t.Fatalf("Bulk(0, 1) = %v", got)
	}
	if got := collect(func(v func(Ref)) { o.Bulk(6, 50, v) }); !slices.Equal(got, []Ref{ObjRef(9)}) {
		t.Fatalf("Bulk(6, 50) = %v", got)
	}
	if got := collect(o.Children); !slices.Equal(got, append([]Ref{ObjRef(1), CellRef(2)}, all...)) {
		t.Fatalf("Children = %v", got)
	}
}

func TestObjCloneBase(t *testing.T) {
	proto := Id(1)
	o := NewObj(&proto, KindWeakMap)
	o.Contained = true
	o.Props = []Prop{{Key: 1}}
	o.Elements = []Value{ObjValue(2)}
	o.Storage = []byte{3}
	o.ExtraRefs = []Ref{CellRef(4)}
	o.Weak.Set(5, ObjValue(6))

	cp := o.CloneBase()
	*cp.Proto = 99
	cp.Props[0].Key = 99
	cp.Elements[0] = UndefValue()
	cp.Storage[0] = 99
	cp.ExtraRefs[0] = CellRef(99)
	cp.Weak.Set(7, UndefValue())
	if *o.Proto != 1 || o.Props[0].Key != 1 || o.Elements[0] != ObjValue(2) ||
		o.Storage[0] != 3 || o.ExtraRefs[0] != CellRef(4) || o.Weak.Live != 1 {
		t.Fatal("CloneBase shares storage with the original")
	}
	if !cp.Contained || cp.Kind != KindWeakMap {
		t.Fatal("CloneBase lost header fields")
	}

	empty := Obj{}
	ec := empty.CloneBase()
	if ec.Proto != nil || ec.Props != nil || ec.Elements != nil || ec.Storage != nil || ec.ExtraRefs != nil || ec.Weak != nil {
		t.Fatal("CloneBase of empty object allocated storage")
	}
	if bc, err := o.CloneBoot(); err != nil || bc.Weak.Live != 1 {
		t.Fatalf("CloneBoot = %+v, %v", bc, err)
	}
}

// --- WeakTable ---

func TestWeakTableSetGetDelete(t *testing.T) {
	var zero WeakTable
	if _, ok := zero.Get(1); ok || zero.Delete(1) {
		t.Fatal("zero WeakTable must be empty")
	}
	zero.Set(1, ObjValue(2))
	if v, ok := zero.Get(1); !ok || v != ObjValue(2) {
		t.Fatal("Set on zero WeakTable")
	}

	w := NewWeakTable()
	w.Set(1, ObjValue(10))
	w.Set(2, ObjValue(20))
	w.Set(1, ObjValue(11)) // overwrite keeps position and live count
	if w.Live != 2 || len(w.Entries) != 2 || w.Entries[0].Val != ObjValue(11) {
		t.Fatalf("overwrite: live=%d entries=%v", w.Live, w.Entries)
	}
	if _, ok := w.Get(3); ok {
		t.Fatal("Get of missing key")
	}
	if !w.Delete(1) || w.Delete(1) || w.Delete(3) {
		t.Fatal("Delete presence reporting")
	}
	if w.Live != 1 || w.Entries[0].Live || w.Entries[0].Val != UndefValue() {
		t.Fatal("Delete must tombstone the entry")
	}
	w.Set(1, ObjValue(12))
	if w.Entries[2].Pos != 2 || w.Live != 2 {
		t.Fatal("re-inserted key must get a fresh position")
	}
}

func TestWeakTableScanWeak(t *testing.T) {
	var nilTable *WeakTable
	pos := uint64(0)
	if nilTable.ScanWeak(&pos, 10, nil) != 0 {
		t.Fatal("ScanWeak on nil table")
	}
	w := NewWeakTable()
	for i := range 5 {
		w.Set(Id(i), ObjValue(Id(i+100)))
	}
	w.Delete(2)
	if w.ScanWeak(&pos, 0, nil) != 0 {
		t.Fatal("ScanWeak with zero limit")
	}

	var keys []Value
	visit := func(k, v Value) {
		if v.ID != k.ID+100 {
			t.Errorf("value %v for key %v", v, k)
		}
		keys = append(keys, k)
	}
	if n := w.ScanWeak(&pos, 3, visit); n != 3 || pos != 3 {
		t.Fatalf("first scan n=%d pos=%d", n, pos)
	}
	if n := w.ScanWeak(&pos, 10, visit); n != 2 || pos != 5 {
		t.Fatalf("second scan n=%d pos=%d", n, pos)
	}
	if !slices.Equal(keys, []Value{ObjValue(0), ObjValue(1), ObjValue(3), ObjValue(4)}) {
		t.Fatalf("scanned keys = %v", keys)
	}
	if n := w.ScanWeak(&pos, 10, visit); n != 0 {
		t.Fatalf("scan past end = %d", n)
	}
}

func TestWeakTableSweepAndCompact(t *testing.T) {
	var nilTable *WeakTable
	pos := uint64(0)
	if nilTable.SweepWeak(&pos, 10, nil) != 0 || nilTable.CompactWithin(10) != 0 {
		t.Fatal("nil table sweep/compact")
	}
	w := NewWeakTable()
	for i := range 6 {
		w.Set(Id(i), UndefValue())
	}
	if w.SweepWeak(&pos, 0, nil) != 0 {
		t.Fatal("SweepWeak with zero limit")
	}
	keep := func(k Id) bool { return k == 4 }
	if n := w.SweepWeak(&pos, 3, keep); n != 3 || w.Live != 3 {
		t.Fatalf("first sweep n=%d live=%d", n, w.Live)
	}
	if w.CompactWithin(100) != 0 {
		t.Fatal("compacted at exactly half live")
	}
	w.SweepWeak(&pos, 10, keep)
	if w.Live != 1 {
		t.Fatalf("live after sweep = %d", w.Live)
	}
	if w.CompactWithin(5) != 0 {
		t.Fatal("compacted past the limit")
	}
	if n := w.CompactWithin(6); n != 6 || len(w.Entries) != 1 {
		t.Fatalf("CompactWithin = %d, entries=%d", n, len(w.Entries))
	}
	if v, ok := w.Get(4); !ok || v != UndefValue() || w.index[4] != 0 {
		t.Fatal("compaction broke the index")
	}
	if NewWeakTable().CompactWithin(10) != 0 {
		t.Fatal("compacted an empty table")
	}
}

func TestWeakTableClone(t *testing.T) {
	var nilTable *WeakTable
	if nilTable.Clone() != nil {
		t.Fatal("Clone of nil table")
	}
	w := NewWeakTable()
	w.Set(1, ObjValue(1))
	cp := w.Clone()
	cp.Set(2, ObjValue(2))
	cp.Set(1, ObjValue(9))
	if w.Live != 1 || len(w.Entries) != 1 || w.Entries[0].Val != ObjValue(1) {
		t.Fatal("Clone shares state")
	}
	if _, ok := w.Get(2); ok {
		t.Fatal("Clone shares the index")
	}
	if cp.Entries[1].Pos != 1 {
		t.Fatal("Clone lost nextPos")
	}
}

// --- StrGc ---

func TestStrGcBasics(t *testing.T) {
	s := NewStrGc()
	if s.Phase() != PhaseIdle {
		t.Fatal("NewStrGc not idle")
	}
	s.SetPhase(PhaseSweep)
	if s.Phase() != PhaseSweep {
		t.Fatal("SetPhase")
	}
	if want := int(unsafe.Sizeof(StrGc{})); s.TableBytes() != want {
		t.Fatalf("empty TableBytes = %d, want %d", s.TableBytes(), want)
	}

	s.Free = make([]StrId, 2, 4)
	s.Color = make([]uint8, 8)
	s.AtomFree = make([]Atom, 3)
	s.GrowLive = make([]bool, 5)
	s.Retired = make([]bool, 6)
	s.GrowFree = make([]int, 1)
	s.WtfFree = make([]uint32, 4)
	if s.BufsFreeLen() != 2 || s.AtomFreeLen() != 3 || s.GrowFreeLen() != 1 || s.WtfFreeLen() != 4 {
		t.Fatal("free lengths without trim")
	}
	want := int(unsafe.Sizeof(StrGc{})) + 16 + 8 + 12 + 5 + 6 + int(unsafe.Sizeof(int(0))) + 16
	if got := s.TableBytes(); got != want {
		t.Fatalf("TableBytes = %d, want %d", got, want)
	}
	s.auxTrim = &auxTrim{kind: auxCells, cells: ListTrim[uint32]{old: make([]uint32, 2)}}
	if got := s.TableBytes(); got != want+s.auxTrim.heapBytes() {
		t.Fatalf("TableBytes with aux trim = %d", got)
	}
}

func TestStrGcFreeLenWithAuxTrim(t *testing.T) {
	s := NewStrGc()
	s.Free = make([]StrId, 1)
	s.AtomFree = make([]Atom, 1)
	s.GrowFree = make([]int, 1)
	s.WtfFree = make([]uint32, 1)
	tests := []struct {
		a    *auxTrim
		get  func() int
		want int
	}{
		{&auxTrim{kind: auxBufs, bufs: ListTrim[StrId]{free: 7}}, s.BufsFreeLen, 7},
		{&auxTrim{kind: auxAtoms, atoms: ListTrim[Atom]{free: 8}}, s.AtomFreeLen, 8},
		{&auxTrim{kind: auxGrow, grow: ListTrim[int]{free: 9}}, s.GrowFreeLen, 9},
		{&auxTrim{kind: auxWtf, wtf: ListTrim[uint32]{free: 10}}, s.WtfFreeLen, 10},
		// A trim of another kind leaves each free count on its plain list.
		{&auxTrim{kind: auxShrink}, s.BufsFreeLen, 1},
		{&auxTrim{kind: auxShrink}, s.AtomFreeLen, 1},
		{&auxTrim{kind: auxShrink}, s.GrowFreeLen, 1},
		{&auxTrim{kind: auxShrink}, s.WtfFreeLen, 1},
	}
	for i, tc := range tests {
		s.auxTrim = tc.a
		if got := tc.get(); got != tc.want {
			t.Errorf("case %d: free len = %d, want %d", i, got, tc.want)
		}
	}
}

func TestStrGcClone(t *testing.T) {
	s := NewStrGc()
	s.SetPhase(PhaseMark)
	s.Free = []StrId{1}
	s.Color = []uint8{ColorBlack}
	s.Debt, s.Reused, s.Wanted = 3, 4, true
	s.Sweep, s.AtomSweep = [2]int{1, 2}, [2]int{3, 4}
	s.AtomFree = []Atom{5}
	s.GrowLive = []bool{true}
	s.Retired = []bool{true}
	s.GrowFree = []int{6}
	s.WtfFree = []uint32{7}
	s.auxTrim = &auxTrim{kind: auxBufs, bufs: ListTrim[StrId]{old: []StrId{8}, free: 1}}

	cp := s.Clone()
	if cp.Phase() != PhaseMark || cp.Debt != 3 || cp.Reused != 4 || !cp.Wanted ||
		cp.Sweep != s.Sweep || cp.AtomSweep != s.AtomSweep || cp.TableBytes() != s.TableBytes() {
		t.Fatal("Clone lost scalar state")
	}
	cp.Free[0], cp.Color[0], cp.AtomFree[0] = 0, 0, 0
	cp.GrowLive[0], cp.Retired[0], cp.GrowFree[0], cp.WtfFree[0] = false, false, 0, 0
	cp.auxTrim.bufs.old[0] = 0
	cp.auxTrim.bufs.free = 0
	if s.Free[0] != 1 || s.Color[0] != ColorBlack || s.AtomFree[0] != 5 || !s.GrowLive[0] ||
		!s.Retired[0] || s.GrowFree[0] != 6 || s.WtfFree[0] != 7 || s.auxTrim.bufs.old[0] != 8 {
		t.Fatal("Clone shares storage")
	}
	if cp.auxTrim == s.auxTrim {
		t.Fatal("Clone shares the aux trim")
	}

	if c := NewStrGc().Clone(); c.Free != nil || c.auxTrim != nil {
		t.Fatal("Clone of empty StrGc allocated")
	}
}

// --- LazyStrGc ---

func TestLazyStrGcUninitialized(t *testing.T) {
	l := NewLazyStrGc()
	if l.IsInit() || l.GetMut() != nil {
		t.Fatal("fresh LazyStrGc is initialized")
	}
	if d := l.Deref(); d == nil || d.Phase() != PhaseIdle || d.BufsFreeLen() != 0 {
		t.Fatal("Deref before init must read as idle")
	}
	if l.Deref() != l.Deref() {
		t.Fatal("Deref before init must return the shared idle state")
	}
	if l.TableBytes() != 0 || l.TakeReused() != 0 || l.BufsFreeLen() != 0 || l.AtomFreeLen() != 0 {
		t.Fatal("uninitialized fast paths must report zero")
	}
	if l.IsInit() {
		t.Fatal("read-only accessors initialized the state")
	}
	if c := l.Clone(); c.IsInit() {
		t.Fatal("Clone of uninitialized LazyStrGc is initialized")
	}
}

func TestLazyStrGcInitialized(t *testing.T) {
	var l LazyStrGc
	g := l.DerefMut()
	if !l.IsInit() || l.GetMut() != g || l.Deref() != g || l.DerefMut() != g {
		t.Fatal("DerefMut must allocate once and be returned by every accessor")
	}
	if g == idleStrGc {
		t.Fatal("DerefMut returned the shared idle state")
	}
	g.Reused = 5
	g.Free = []StrId{1, 2}
	g.AtomFree = []Atom{3}
	if l.TakeReused() != 5 || l.TakeReused() != 0 {
		t.Fatal("TakeReused must drain the counter")
	}
	if l.BufsFreeLen() != 2 || l.AtomFreeLen() != 1 {
		t.Fatal("free lengths after init")
	}
	if l.TableBytes() != g.TableBytes() || l.TableBytes() == 0 {
		t.Fatal("TableBytes after init")
	}

	cp := l.Clone()
	if !cp.IsInit() || cp.GetMut() == g {
		t.Fatal("Clone must deep-copy initialized state")
	}
	cp.GetMut().Free[0] = 9
	if g.Free[0] != 1 {
		t.Fatal("Clone shares free list")
	}
	if idleStrGc.Phase() != PhaseIdle || len(idleStrGc.Free) != 0 {
		t.Fatal("shared idle state was modified")
	}
}
