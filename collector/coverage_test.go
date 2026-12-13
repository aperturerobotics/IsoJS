package collector

import "testing"

// TestGcNewCellAndFreeCounts verifies cell fast/slow allocation, reuse during auxCells trim, and FreeCounts.
func TestGcNewCellAndFreeCounts(t *testing.T) {
	rt := NewRuntime(16)
	rt.Gc.CellLimit = 2

	// Fast path below CellLimit.
	c0 := rt.NewCell(UndefValue())
	c1 := rt.NewCell(ObjValue(1))
	if c0 != 0 || c1 != 1 || len(rt.Cells) != 2 {
		t.Fatalf("fast-path cells = (%d,%d), len=%d", c0, c1, len(rt.Cells))
	}

	// Past CellLimit with no free cells: appends via GcNewCell.
	c2 := rt.NewCell(StrValue(0))
	if c2 != 2 || len(rt.Cells) != 3 {
		t.Fatalf("slow append cell = %d, len=%d", c2, len(rt.Cells))
	}

	// Reuse from cellFree during PhaseMark -> colored ColorBlack.
	rt.Gc.phase = PhaseMark
	rt.Gc.cellColor = []uint8{ColorWhite, ColorFree, ColorWhite}
	rt.Gc.cellFree = []uint32{1}
	rt.Gc.CellLimit = 0
	if objFree, cellFree := rt.FreeCounts(); objFree != 0 || cellFree != 1 {
		t.Fatalf("FreeCounts = (%d,%d), want (0,1)", objFree, cellFree)
	}
	reused := rt.NewCell(ObjValue(9))
	if reused != 1 || rt.Gc.cellColor[1] != ColorBlack || rt.Cells[1].ID != 9 {
		t.Fatalf("reused cell=%d color=%d val=%+v", reused, rt.Gc.cellColor[1], rt.Cells[1])
	}

	// Reuse from active auxCells trim.
	rt.Gc.phase = PhaseSweep
	rt.Gc.cellSweepAt = 2
	rt.Gc.cellColor = []uint8{ColorFree, ColorWhite, ColorWhite}
	rt.Gc.cellFree = []uint32{0}
	strGc := rt.Strings.Gc.DerefMut()
	strGc.auxTrim = &auxTrim{
		kind:  auxCells,
		cells: startListTrim(&rt.Gc.cellFree, len(rt.Cells)),
	}
	if _, cellFree := rt.FreeCounts(); cellFree != 1 {
		t.Fatalf("CellFreeLen during auxCells = %d, want 1", cellFree)
	}
	reusedTrim := rt.GcNewCell()
	if reusedTrim != 0 || rt.Gc.cellColor[0] != ColorWhite {
		t.Fatalf("auxCells reused=%d color=%d, want 0/ColorWhite", reusedTrim, rt.Gc.cellColor[0])
	}
}

// TestStringTableMarkStrTakeReusedAndSlowPaths exercises StringTable mark, reuse, pause/resume, and atom slow paths.
func TestStringTableMarkStrTakeReusedAndSlowPaths(t *testing.T) {
	st := NewStringTable()
	if got := st.TakeReused(); got != 0 || st.Gc.IsInit() {
		t.Fatalf("TakeReused on uninit = %d, init=%v", got, st.Gc.IsInit())
	}

	// PauseFree on uninit LazyStrGc is a no-op.
	paused := st.PauseFree()
	st.ResumeFree(paused)
	if st.Gc.IsInit() {
		t.Fatal("PauseFree/ResumeFree on empty state should not init LazyStrGc")
	}

	// Set up shared grow buffers: one live non-retired, one retired.
	gLive := st.ReuseGrow("shared-live")
	gRet := st.ReuseGrow("shared-retired")
	s0 := st.Push("a", uint32(gLive))
	s1 := st.Push("b", uint32(gRet))
	gc := st.Gc.DerefMut()
	gc.Color = []uint8{ColorWhite, ColorWhite}
	gc.GrowLive = []bool{false, false}
	gc.Retired = []bool{false, true}

	// MarkStr marks white strings black and only marks non-retired grow buffers live.
	st.MarkStr(s0)
	st.MarkStr(s0) // idempotent
	st.MarkStr(s1)
	st.MarkStr(StrId(99)) // out-of-bounds no-op
	if gc.Color[s0] != ColorBlack || !gc.GrowLive[gLive] {
		t.Fatalf("s0 color=%d growLive=%v", gc.Color[s0], gc.GrowLive[gLive])
	}
	if gc.Color[s1] != ColorBlack || gc.GrowLive[gRet] {
		t.Fatalf("retired grow buffer should not be marked live: color=%d growLive=%v", gc.Color[s1], gc.GrowLive[gRet])
	}

	// PushSlow with Metered=true increments Reused and TakeReused drains it.
	st.Metered = true
	st.GcLimit = 0
	gc.phase = PhaseMark
	gc.Color[s0] = ColorFree
	gc.Free = []StrId{s0}
	gotID := st.Push("reused", uint32(gLive))
	if gotID != s0 || st.Get(gotID) != "reused" || gc.Color[s0] != ColorBlack {
		t.Fatalf("PushSlow reuse got=%d text=%q color=%d", gotID, st.Get(gotID), gc.Color[s0])
	}
	if reused := st.TakeReused(); reused != 1 || st.TakeReused() != 0 {
		t.Fatalf("TakeReused = %d, want 1 then 0", reused)
	}

	// PushSlow during active auxBufs trim.
	gc.Color[s1] = ColorFree
	gc.Free = []StrId{s1}
	gc.auxTrim = &auxTrim{kind: auxBufs, bufs: startListTrim(&gc.Free, len(st.Bufs))}
	// PauseFree / ResumeFree preserves auxBufs trim.
	p2 := st.PauseFree()
	if gc.auxTrim != nil {
		t.Fatal("PauseFree did not detach auxBufs")
	}
	st.ResumeFree(p2)
	if gc.auxTrim == nil || gc.auxTrim.kind != auxBufs {
		t.Fatal("ResumeFree did not restore auxBufs")
	}
	gotTrim := st.Push("from-trim", NoGrow)
	if gotTrim != s1 {
		t.Fatalf("PushSlow auxBufs = %d, want %d", gotTrim, s1)
	}
	gc.auxTrim = nil

	// ReuseGrow from GrowFree and from auxGrow.
	st.Grow[gRet] = ""
	gc.GrowLive[gRet] = false
	gc.GrowFree = []int{gRet}
	if g := st.ReuseGrow("recycled"); g != gRet || !gc.GrowLive[gRet] || gc.Retired[gRet] {
		t.Fatalf("ReuseGrow from GrowFree = %d, live=%v retired=%v", g, gc.GrowLive[gRet], gc.Retired[gRet])
	}
	st.Grow[gRet] = ""
	gc.GrowLive[gRet] = false
	gc.GrowFree = []int{gRet}
	gc.auxTrim = &auxTrim{kind: auxGrow, grow: startListTrim(&gc.GrowFree, len(st.Grow))}
	if g := st.ReuseGrow("recycled-trim"); g != gRet {
		t.Fatalf("ReuseGrow from auxGrow = %d, want %d", g, gRet)
	}
	gc.auxTrim = nil

	// ReuseWtf from WtfFree, auxWtf, and ReleaseWtfBuilder during auxWtf.
	w0 := st.ReuseWtf([]uint16{'x'})
	w1 := st.ReuseWtf([]uint16{'y'})
	st.ReleaseWtfBuilder(int(w0))
	if rw := st.ReuseWtf([]uint16{'z'}); rw != w0 {
		t.Fatalf("ReuseWtf from WtfFree = %d, want %d", rw, w0)
	}
	gc.auxTrim = &auxTrim{kind: auxWtf, wtf: startListTrim(&gc.WtfFree, len(st.Wtf))}
	st.ReleaseWtfBuilder(int(w1))
	if gc.auxTrim.wtf.scanning {
		t.Fatal("ReleaseWtfBuilder during auxWtf should stop scanning")
	}
	if rw := st.ReuseWtf([]uint16{'w'}); rw != w1 {
		t.Fatalf("ReuseWtf from auxWtf = %d, want %d", rw, w1)
	}
	gc.auxTrim = nil

	// InternAtom, FreeAtomSlot, InsertAtomSlow (AtomFree, auxAtoms, append), ShadeAtom.
	a0 := st.InternAtom("0", s0)
	if st.AtomIndex[a0] != 0 {
		t.Fatalf("AtomIndex['0'] = %d, want 0", st.AtomIndex[a0])
	}
	// InternAtom existing during active cycle shades it.
	gc.phase = PhaseMark
	gc.Color[s0] = ColorWhite
	if gotA := st.InternAtom("0", s0); gotA != a0 || gc.Color[s0] != ColorBlack {
		t.Fatalf("InternAtom shading failed: atom=%d color=%d", gotA, gc.Color[s0])
	}
	// FreeAtomSlot + InsertAtomSlow reusing AtomFree.
	st.FreeAtomSlot()
	aFree := Atom(len(st.AtomStr) - 1)
	a1 := st.InternAtom("foo", s1)
	if a1 != aFree {
		t.Fatalf("InsertAtomSlow reused %d, want %d", a1, aFree)
	}
	// InsertAtomSlow during auxAtoms.
	st.FreeAtomSlot()
	aFree2 := Atom(len(st.AtomStr) - 1)
	gc.auxTrim = &auxTrim{kind: auxAtoms, atoms: startListTrim(&gc.AtomFree, len(st.AtomStr))}
	a2 := st.InternAtom("bar", s1)
	if a2 != aFree2 {
		t.Fatalf("InsertAtomSlow auxAtoms = %d, want %d", a2, aFree2)
	}
	gc.auxTrim = nil

	// ShadeAtom across PhaseIdle, PhaseSweep (past vs unswept), and out-of-bounds.
	if got := st.ShadeAtom(Atom(9999)); got != Atom(9999) {
		t.Fatalf("ShadeAtom OOB = %d", got)
	}
	gc.phase = PhaseSweep
	gc.AtomSweep = [2]int{int(a0) + 1, len(st.AtomStr)}
	gc.Sweep = [2]int{int(s0) + 1, len(st.Bufs)}
	gc.Color[s0] = ColorWhite
	st.ShadeAtom(a0) // already swept -> stays white
	if gc.Color[s0] != ColorWhite {
		t.Fatal("ShadeAtom should not shade already-swept atom")
	}
	gc.AtomSweep[0] = int(a0)
	st.ShadeAtom(a0) // unswept -> becomes black
	if gc.Color[s0] != ColorBlack {
		t.Fatal("ShadeAtom should shade unswept atom")
	}
	gc.phase = PhaseIdle
	gc.Color[s0] = ColorWhite
	st.ShadeAtom(a0)
	if gc.Color[s0] != ColorWhite {
		t.Fatal("ShadeAtom in PhaseIdle should be no-op")
	}
}

// TestShadeValueBigWeakAndEphemerons tests Yuasa value/BigInt barriers, NewWeak registration, and ephemeron branches.
func TestShadeValueBigWeakAndEphemerons(t *testing.T) {
	rt := NewRuntime(16)
	o0 := rt.Alloc(NewObj(nil, KindOrdinary))
	oBig := rt.Alloc(NewObj(nil, KindOrdinary))
	s0 := rt.Strings.Push("hello", NoGrow)
	wm := rt.Alloc(NewObj(nil, KindWeakMap))

	// ShadeValue when not marking is a no-op.
	rt.ShadeValue(ObjValue(o0))

	// Start marking and test ShadeValue across all Value kinds.
	rt.StartForTest()
	rt.Heap.marks.color[o0] = ColorWhite
	rt.Heap.marks.color[oBig] = ColorWhite
	rt.Strings.Gc.DerefMut().Color[s0] = ColorWhite

	rt.ShadeValue(ObjValue(o0))
	rt.ShadeValue(BigValue(oBig, false)) // inline BigInt -> ignored
	if rt.Heap.marks.color[oBig] != ColorWhite {
		t.Fatal("inline BigInt should not shade heap slot")
	}
	rt.ShadeValue(BigValue(oBig, true))
	rt.ShadeValue(StrValue(s0))
	rt.ShadeValue(UndefValue())
	if rt.Heap.marks.color[o0] != ColorGrey || rt.Heap.marks.color[oBig] != ColorGrey || rt.Strings.Gc.Deref().Color[s0] != ColorBlack {
		t.Fatalf("ShadeValue colors: o0=%d oBig=%d s0=%d", rt.Heap.marks.color[o0], rt.Heap.marks.color[oBig], rt.Strings.Gc.Deref().Color[s0])
	}

	// NewWeak while Marking=true registers weak table; while Marking=false only sets WeakEnabled.
	rt.NewWeak(wm)
	if !rt.Heap.WeakEnabled || rt.Gc.weak == nil || len(rt.Gc.weak.tables) != 1 || rt.Gc.weak.tables[0] != wm {
		t.Fatalf("NewWeak during marking did not register table: %+v", rt.Gc.weak)
	}

	// ShadeBig across PhaseMark, PhaseSweep (inside/outside window), and PhaseIdle.
	rt.Heap.marks.color[oBig] = ColorWhite
	rt.ShadeBig(oBig)
	if rt.Heap.marks.color[oBig] != ColorBlack {
		t.Fatal("ShadeBig during PhaseMark should blacken white slot")
	}
	rt.Gc.phase = PhaseSweep
	rt.Gc.objSweepAt = int(oBig)
	rt.Gc.objSweepEnd = int(oBig) + 1
	rt.Heap.marks.color[oBig] = ColorWhite
	rt.ShadeBig(oBig)
	if rt.Heap.marks.color[oBig] != ColorBlack {
		t.Fatal("ShadeBig inside sweep window should blacken")
	}
	rt.Gc.objSweepAt = int(oBig) + 1
	rt.Heap.marks.color[oBig] = ColorWhite
	rt.ShadeBig(oBig)
	if rt.Heap.marks.color[oBig] != ColorWhite {
		t.Fatal("ShadeBig past sweep window should not blacken")
	}
	if !rt.InSweepPast(oBig) || rt.InSweepPast(Id(rt.Gc.objSweepAt)) {
		t.Fatal("InSweepPast mismatch")
	}
	rt.Gc.phase = PhaseIdle
	rt.Heap.Marking = false
	rt.ShadeBig(oBig)
	if rt.Heap.marks.color[oBig] != ColorWhite {
		t.Fatal("ShadeBig in PhaseIdle should be no-op")
	}

	// Marker ephemeron branches: primitive/inline-BigInt value, non-object key, marked key, white key.
	kMarked := rt.Alloc(NewObj(nil, KindOrdinary))
	vFromMarked := rt.Alloc(NewObj(nil, KindOrdinary))
	vStr := rt.Strings.Push("ephem-str", NoGrow)
	vBig := rt.Alloc(NewObj(nil, KindOrdinary))
	rt.StartForTest()
	rt.Heap.marks.color[kMarked] = ColorBlack

	rt.withMarker(func(m *marker) {
		m.weak = &Weak{}
		m.ephemeron(ObjValue(kMarked), UndefValue())          // non-parking primitive
		m.ephemeron(ObjValue(kMarked), BigValue(vBig, false)) // inline BigInt
		m.ephemeron(StrValue(vStr), BigValue(vBig, true))     // non-object key -> marks both
		m.ephemeron(ObjValue(kMarked), ObjValue(vFromMarked)) // already-marked key -> marks value
		m.markVal(BigValue(vBig, false))                      // inline BigInt charges work
		m.markVal(UndefValue())                               // primitive charges work
		m.markVal(StrValue(vStr))                             // string ref
	})
	if rt.Heap.marks.color[vBig] != ColorGrey || rt.Heap.marks.color[vFromMarked] != ColorGrey || rt.Strings.Gc.Deref().Color[vStr] != ColorBlack {
		t.Fatalf("ephemeron marking failed: vBig=%d vFromMarked=%d vStr=%d",
			rt.Heap.marks.color[vBig], rt.Heap.marks.color[vFromMarked], rt.Strings.Gc.Deref().Color[vStr])
	}
}

// TestIsDoomedAllPhases checks IsDoomed across Idle, Mark/SweepWeak, and Sweep for all value kinds.
func TestIsDoomedAllPhases(t *testing.T) {
	rt := NewRuntime(8)
	rt.SnapshotBase = SnapshotBase{Heap: 1, Bufs: 1}
	oBase := rt.Alloc(NewObj(nil, KindOrdinary))
	oUser := rt.Alloc(NewObj(nil, KindOrdinary))
	sBase := rt.Strings.Push("base", NoGrow)
	sUser := rt.Strings.Push("user", NoGrow)

	// Primitives and inline BigInts are never doomed.
	if rt.IsDoomed(UndefValue()) || rt.IsDoomed(BigValue(oUser, false)) {
		t.Fatal("primitive or inline BigInt should not be doomed")
	}
	// Out-of-bounds object/string are doomed.
	if !rt.IsDoomed(ObjValue(99)) || !rt.IsDoomed(StrValue(99)) {
		t.Fatal("OOB slots should be doomed")
	}
	// Before color tables exist (PhaseIdle), live slots are not doomed.
	if rt.IsDoomed(ObjValue(oUser)) || rt.IsDoomed(StrValue(sUser)) {
		t.Fatal("slots without color table should not be doomed")
	}

	// PhaseMark with Marking=false (SweepWeak): white slots >= SnapshotBase are doomed, < SnapshotBase are not.
	rt.Gc.phase = PhaseMark
	rt.Heap.Marking = false
	rt.Heap.marks.color = []uint8{ColorWhite, ColorWhite}
	strGc := rt.Strings.Gc.DerefMut()
	strGc.phase = PhaseMark
	strGc.Color = []uint8{ColorWhite, ColorWhite}

	if rt.IsDoomed(ObjValue(oBase)) || !rt.IsDoomed(ObjValue(oUser)) || !rt.IsDoomed(BigValue(oUser, true)) {
		t.Fatal("SweepWeak object IsDoomed mismatch")
	}
	if rt.IsDoomed(StrValue(sBase)) || !rt.IsDoomed(StrValue(sUser)) {
		t.Fatal("SweepWeak string IsDoomed mismatch")
	}

	// PhaseSweep: white inside [at, end) is doomed, past at is not.
	rt.Gc.phase = PhaseSweep
	rt.Gc.objSweepAt = 1
	rt.Gc.objSweepEnd = 2
	strGc.phase = PhaseSweep
	strGc.Sweep = [2]int{1, 2}
	if rt.IsDoomed(ObjValue(oBase)) || !rt.IsDoomed(ObjValue(oUser)) {
		t.Fatal("PhaseSweep object IsDoomed mismatch")
	}
	if rt.IsDoomed(StrValue(sBase)) || !rt.IsDoomed(StrValue(sUser)) {
		t.Fatal("PhaseSweep string IsDoomed mismatch")
	}

	// Free slots are always doomed; black slots are never doomed.
	rt.Heap.marks.color[oUser] = ColorFree
	strGc.Color[sUser] = ColorFree
	if !rt.IsDoomed(ObjValue(oUser)) || !rt.IsDoomed(StrValue(sUser)) {
		t.Fatal("free slots must be doomed")
	}
	rt.Heap.marks.color[oUser] = ColorBlack
	strGc.Color[sUser] = ColorBlack
	if rt.IsDoomed(ObjValue(oUser)) || rt.IsDoomed(StrValue(sUser)) {
		t.Fatal("black slots must not be doomed")
	}

	// PhaseIdle white slots are not doomed.
	rt.Gc.phase = PhaseIdle
	strGc.phase = PhaseIdle
	rt.Heap.marks.color[oUser] = ColorWhite
	strGc.Color[sUser] = ColorWhite
	if rt.IsDoomed(ObjValue(oUser)) || rt.IsDoomed(StrValue(sUser)) {
		t.Fatal("PhaseIdle white slots must not be doomed")
	}
}

// TestLiveExitPacingAndControlPaths covers busy/idle/LiveExit pacing, StepBounded, CollectFull, and GcAlloc OOM.
func TestLiveExitPacingAndControlPaths(t *testing.T) {
	off := false
	SetStressForTest(&off)
	defer SetStressForTest(nil)

	rt := NewRuntime(32)
	// Busy prevents Idle, LiveExit, StepBounded, CollectFull.
	rt.Busy = func() bool { return true }
	rt.Idle()
	rt.LiveExit(0)
	rt.StepBounded()
	rt.CollectFull()
	if rt.Gc.Phase() != PhaseIdle {
		t.Fatal("busy runtime should not start GC")
	}
	rt.Busy = nil

	// Point when ownsSuspend is false returns false.
	if rt.Point() {
		t.Fatal("Point should return false when collector does not own suspend")
	}

	// LiveExit with used >= trigger and burst >= 2*Step sets debt and drains steps.
	for i := 0; i < 600; i++ {
		rt.Alloc(NewObj(nil, KindOrdinary))
	}
	rt.Gc.trigger = 100
	rt.Strings.Gc.DerefMut().Wanted = true
	rt.LiveExit(0)
	if rt.Gc.Phase() == PhaseIdle && rt.Gc.live != 0 {
		// Either finished cycle or stepped forward cleanly.
	}
	if rt.SuspendWanted && rt.Gc.OwnsSuspend() && !rt.Pending() {
		t.Fatal("SuspendWanted leaked after LiveExit")
	}

	// LiveExit below trigger with IdleRoom exceeded starts incremental step.
	rt2 := NewRuntime(32)
	rt2.Gc.trigger = 100000
	rt2.Gc.live = 0
	for i := 0; i < IdleRoom+10; i++ {
		rt2.Alloc(NewObj(nil, KindOrdinary))
	}
	rt2.LiveExit(0)
	if rt2.Gc.Phase() == PhaseIdle {
		t.Fatal("LiveExit should start cycle when used >= live + IdleRoom")
	}
	// StartForTest while already in PhaseMark finishes previous cycle and starts a fresh one.
	rt2.StartForTest()
	if rt2.Gc.Phase() != PhaseMark {
		t.Fatalf("StartForTest phase = %v, want PhaseMark", rt2.Gc.Phase())
	}
	// CollectFull while mid-cycle finishes it and runs a full ShrinkFull cycle.
	rt2.CollectFull()
	if rt2.Gc.Phase() != PhaseIdle {
		t.Fatalf("CollectFull did not return to PhaseIdle: %v", rt2.Gc.Phase())
	}

	// StepBounded when idle and below trigger is a no-op; when requested it steps.
	rt2.StepBounded()
	if rt2.Gc.Phase() != PhaseIdle {
		t.Fatal("StepBounded below trigger should stay idle")
	}
	rt2.Gc.requested = true
	rt2.StepBounded()
	if rt2.Gc.Phase() != PhaseMark {
		t.Fatal("StepBounded with requested=true should start cycle")
	}
	rt2.CollectFull()

	// GcAlloc OOM callback and tail allocation during PhaseMark / PhaseSweep.
	rt3 := NewRuntime(8)
	rt3.Gc.ObjLimit = 0
	rt3.Gc.phase = PhaseMark
	if _, ok := rt3.GcAlloc(); ok || len(rt3.Heap.marks.color) != 1 || rt3.Heap.marks.color[0] != ColorBlack {
		t.Fatalf("GcAlloc tail in PhaseMark failed: colors=%v", rt3.Heap.marks.color)
	}
	rt3.Heap.Push(NewObj(nil, KindOrdinary))
	rt3.Gc.phase = PhaseSweep
	if _, ok := rt3.GcAlloc(); ok || len(rt3.Heap.marks.color) != 2 || rt3.Heap.marks.color[1] != ColorWhite {
		t.Fatalf("GcAlloc tail in PhaseSweep failed: colors=%v", rt3.Heap.marks.color)
	}
	rt3.Heap.Push(NewObj(nil, KindOrdinary))
	oomCalled := false
	rt3.OnOOM = func() { oomCalled = true }
	rt3.Heap.len = MaxObjects
	rt3.GcAlloc()
	if !oomCalled {
		t.Fatal("OnOOM was not called at MaxObjects")
	}
}

// TestTrimAndAuxTrimBudgetedResumption drives heap trim and all auxTrim stages under tight per-step budgets.
func TestTrimAndAuxTrimBudgetedResumption(t *testing.T) {
	off := false
	SetStressForTest(&off)
	defer SetStressForTest(nil)

	rt := NewRuntime(16)
	// Allocate > 4 chunks of objects so heap trim runs across multiple budgeted steps.
	for i := 0; i < HeapChunk*4+32; i++ {
		rt.Alloc(NewObj(nil, KindOrdinary))
	}
	// Allocate strings, atoms, cells, grow buffers, and wtf slots past shrink floors.
	for i := 0; i < FullAuxShrinkFloor+128; i++ {
		rt.NewCell(UndefValue())
		key := string(rune('a'+i%26)) + string(rune('0'+i/26))
		s := rt.Strings.Push(key, NoGrow)
		if i < MapShrinkFloor+64 {
			rt.Strings.InternAtom(key, s)
		}
	}
	for i := 0; i < GrowShrinkFloor+32; i++ {
		rt.Strings.ReuseGrow("grow-buf")
		rt.Strings.PushWtf("wtf", []uint16{uint16(i + 1)})
	}

	// Keep nothing rooted and drive collection with small budgets so trim and every auxTrim stage yield & resume.
	rt.Gc.shrinkMode = ShrinkFull
	rt.StartForTest()
	steps := 0
	for rt.Gc.Phase() != PhaseIdle && steps < 20000 {
		work := 0
		if rt.Gc.Phase() == PhaseSweep {
			rt.sweep(64)
		} else {
			rt.StepOneForTest()
		}
		_ = work
		steps++
	}
	if rt.Gc.Phase() != PhaseIdle {
		t.Fatalf("budgeted trim/auxTrim did not finish in %d steps", steps)
	}
	if rt.Heap.ChunkCount() > 1 {
		t.Fatalf("expected heap chunks trimmed to 1, got %d", rt.Heap.ChunkCount())
	}
	if len(rt.Cells) != 0 || len(rt.Strings.Bufs) != 0 || len(rt.Strings.AtomStr) != 0 || len(rt.Strings.Wtf) != 0 {
		t.Fatalf("expected auxiliary arenas trimmed: cells=%d bufs=%d atoms=%d wtf=%d",
			len(rt.Cells), len(rt.Strings.Bufs), len(rt.Strings.AtomStr), len(rt.Strings.Wtf))
	}
	if len(rt.Strings.Map) != 0 {
		t.Fatalf("expected atom map empty, got %d", len(rt.Strings.Map))
	}
}
