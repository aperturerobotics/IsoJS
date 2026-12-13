package collector

import (
	"fmt"
	"testing"
)

func TestRuntimeMarkSweepReclaimsUnreachableGraph(t *testing.T) {
	// Build a reachable chain plus unreachable cycles, cells, strings, and atoms.
	rt := NewRuntime(16)
	rt.Stats = &HeapStats{}

	rootObj := rt.Alloc(NewObj(nil, KindOrdinary))
	childObj := rt.Alloc(NewObj(nil, KindOrdinary))
	deadA := rt.Alloc(NewObj(nil, KindOrdinary))
	deadB := rt.Alloc(NewObj(nil, KindOrdinary))

	liveStr := rt.Strings.Push("live-prop", NoGrow)
	deadStr := rt.Strings.Push("dead-prop", NoGrow)
	liveAtom := rt.Strings.InternAtom("live-prop", liveStr)
	deadAtom := rt.Strings.InternAtom("dead-prop", deadStr)

	liveCell := rt.NewCell(ObjValue(childObj))
	deadCell := rt.NewCell(ObjValue(deadA))

	rt.Heap.GetMut(int(rootObj)).Props = []Prop{{Key: liveAtom, Val: StrValue(liveStr)}}
	rt.Heap.GetMut(int(rootObj)).ExtraRefs = []Ref{CellRef(liveCell)}
	rt.Heap.GetMut(int(deadA)).Props = []Prop{{Key: deadAtom, Val: ObjValue(deadB)}}
	rt.Heap.GetMut(int(deadB)).Elements = []Value{ObjValue(deadA)}
	_ = deadCell

	var swept []Id
	rt.OnSweepObj = func(id Id, _ *Obj) {
		swept = append(swept, id)
	}
	rt.Roots = func(visit func(Ref)) {
		visit(ObjRef(rootObj))
	}

	rt.CollectFull()

	if rt.Gc.Phase() != PhaseIdle {
		t.Fatalf("expected PhaseIdle after CollectFull, got %v", rt.Gc.Phase())
	}
	if len(swept) != 2 {
		t.Fatalf("expected 2 dead objects swept, got %v", swept)
	}
	if rt.Gc.FreeLen() != 2 {
		t.Fatalf("expected 2 free object slots, got %d", rt.Gc.FreeLen())
	}

	// Verify auxiliary cell, string, and atom free counts.
	if rt.CellFreeLen() != 1 {
		t.Fatalf("expected 1 free cell slot, got %d", rt.CellFreeLen())
	}
	if rt.Strings.BufsFreeLen() != 1 {
		t.Fatalf("expected 1 free string slot, got %d", rt.Strings.BufsFreeLen())
	}
	if rt.Strings.AtomFreeLen() != 1 {
		t.Fatalf("expected 1 free atom slot, got %d", rt.Strings.AtomFreeLen())
	}
	if _, ok := rt.Strings.Map["live-prop"]; !ok {
		t.Fatal("expected live-prop atom to remain interned")
	}
	if _, ok := rt.Strings.Map["dead-prop"]; ok {
		t.Fatal("expected dead-prop atom to be removed from Map")
	}
	if rt.Stats.Steps == 0 || rt.Stats.PeakObjects < 4 {
		t.Fatalf("expected stats to record steps and peaks, got %+v", rt.Stats)
	}
}

func TestRuntimeYuasaWriteBarriersPreserveSnapshotObjects(t *testing.T) {
	// Verify Heap.GetMut, CellWrite, ShadeValue, ShadeAtom, and ShadeBig barriers during marking.
	rt := NewRuntime(16)
	holder := rt.Alloc(NewObj(nil, KindOrdinary))
	secret := rt.Alloc(NewObj(nil, KindOrdinary))
	cellSecret := rt.Alloc(NewObj(nil, KindOrdinary))
	weakReadVal := rt.Alloc(NewObj(nil, KindOrdinary))
	bigVal := rt.Alloc(NewObj(nil, KindOrdinary))
	atomStr := rt.Strings.Push("shaded-atom", NoGrow)
	shadedAtom := rt.Strings.InternAtom("shaded-atom", atomStr)

	rt.Heap.GetMut(int(holder)).Elements = []Value{ObjValue(secret)}
	cellIdx := rt.NewCell(ObjValue(cellSecret))

	rt.Roots = func(visit func(Ref)) {
		visit(ObjRef(holder))
		visit(CellRef(cellIdx))
	}

	// Start marking: roots are shaded grey/black, then mutate before tracing finishes.
	rt.StartForTest()
	if !rt.Heap.Marking {
		t.Fatal("expected Heap.Marking to be true after StartForTest")
	}

	// Overwrite holder's reference to secret: Yuasa barrier must preserve secret.
	rt.Heap.GetMut(int(holder)).Elements[0] = UndefValue()

	// Overwrite cell's reference to cellSecret: CellWrite must preserve cellSecret.
	rt.CellWrite(int(cellIdx), UndefValue())

	// Shade a WeakMap-read value, a cached BigInt, and an interned Atom.
	rt.ShadeValue(ObjValue(weakReadVal))
	rt.ShadeBig(bigVal)
	rt.ShadeAtom(shadedAtom)

	for !rt.StepOneForTest() {
	}

	// None of the five barrier-protected objects or the shaded atom should be freed.
	if rt.Gc.FreeLen() != 0 {
		t.Fatalf("expected 0 freed objects (all protected by barriers), got %d", rt.Gc.FreeLen())
	}
	if rt.Strings.AtomFreeLen() != 0 {
		t.Fatalf("expected 0 freed atoms, got %d", rt.Strings.AtomFreeLen())
	}
}

func TestRuntimeHayesEphemeronWeakMapChainAndDeadCycles(t *testing.T) {
	// Verify Hayes ephemerons: live key chains survive regardless of insertion order,
	// while a value whose only reference is its own dead key is collected.
	rt := NewRuntime(32)
	wm := rt.Alloc(NewObj(nil, KindWeakMap))
	ws := rt.Alloc(NewObj(nil, KindWeakSet))
	rt.NewWeak(wm)
	rt.NewWeak(ws)

	k1 := rt.Alloc(NewObj(nil, KindOrdinary))
	k2 := rt.Alloc(NewObj(nil, KindOrdinary))
	k3 := rt.Alloc(NewObj(nil, KindOrdinary))
	deadKey := rt.Alloc(NewObj(nil, KindOrdinary))
	deadVal := rt.Alloc(NewObj(nil, KindOrdinary))
	liveStr := rt.Strings.Push("ephemeron-str", NoGrow)

	// Reverse insertion order: k2 -> k3, k1 -> k2, k3 -> liveStr.
	// Also deadKey -> deadVal and deadVal -> deadKey (self-referential dead cycle).
	wmObj := rt.Heap.GetMut(int(wm))
	wmObj.Weak.Set(k2, ObjValue(k3))
	wmObj.Weak.Set(k1, ObjValue(k2))
	wmObj.Weak.Set(k3, StrValue(liveStr))
	wmObj.Weak.Set(deadKey, ObjValue(deadVal))
	rt.Heap.GetMut(int(deadVal)).Elements = []Value{ObjValue(deadKey)}

	wsObj := rt.Heap.GetMut(int(ws))
	wsObj.Weak.Set(k1, UndefValue())
	wsObj.Weak.Set(deadKey, UndefValue())

	rt.Roots = func(visit func(Ref)) {
		visit(ObjRef(wm))
		visit(ObjRef(ws))
		visit(ObjRef(k1))
	}

	rt.CollectFull()

	// Live chain k1 -> k2 -> k3 -> liveStr must survive.
	if _, ok := rt.Heap.Get(int(wm)).Weak.Get(k1); !ok {
		t.Fatal("expected k1 entry to survive")
	}
	if _, ok := rt.Heap.Get(int(wm)).Weak.Get(k2); !ok {
		t.Fatal("expected k2 entry to survive via k1->k2 ephemeron")
	}
	if _, ok := rt.Heap.Get(int(wm)).Weak.Get(k3); !ok {
		t.Fatal("expected k3 entry to survive via k2->k3 ephemeron")
	}

	// Dead cycle (deadKey, deadVal) must be swept from both WeakMap and WeakSet.
	if _, ok := rt.Heap.Get(int(wm)).Weak.Get(deadKey); ok {
		t.Fatal("expected deadKey to be deleted from WeakMap")
	}
	if _, ok := rt.Heap.Get(int(ws)).Weak.Get(deadKey); ok {
		t.Fatal("expected deadKey to be deleted from WeakSet")
	}
	if rt.Gc.FreeLen() != 2 {
		t.Fatalf("expected 2 dead objects (deadKey, deadVal) freed, got %d", rt.Gc.FreeLen())
	}
	if rt.Strings.BufsFreeLen() != 0 {
		t.Fatalf("expected ephemeron-str to survive, got %d free strings", rt.Strings.BufsFreeLen())
	}
}

func TestRuntimeStressModeIncrementalSteps(t *testing.T) {
	// Exercise chunked bulk tracing, weak scanning, and sweeping under stress mode.
	on := true
	SetStressForTest(&on)
	defer SetStressForTest(nil)

	rt := NewRuntime(32)
	bigObj := rt.Alloc(NewObj(nil, KindOrdinary))
	wm := rt.Alloc(NewObj(nil, KindWeakMap))
	rt.NewWeak(wm)

	// Populate more than StressChunk elements and weak entries to force multi-step resume.
	elems := make([]Value, 80)
	for i := range elems {
		child := rt.Alloc(NewObj(nil, KindOrdinary))
		elems[i] = ObjValue(child)
		rt.Heap.GetMut(int(wm)).Weak.Set(child, ObjValue(bigObj))
	}
	rt.Heap.GetMut(int(bigObj)).Elements = elems
	dead := rt.Alloc(NewObj(nil, KindOrdinary))
	rt.Heap.GetMut(int(wm)).Weak.Set(dead, ObjValue(dead))

	rt.Roots = func(visit func(Ref)) {
		visit(ObjRef(bigObj))
		visit(ObjRef(wm))
	}

	rt.StartForTest()
	steps := 0
	for !rt.StepOneForTest() {
		steps++
		if steps > 1000 {
			t.Fatal("stress-mode cycle failed to converge within 1000 steps")
		}
	}
	if steps < 3 {
		t.Fatalf("expected multiple incremental steps in stress mode, got %d", steps)
	}
	if rt.Gc.FreeLen() != 1 {
		t.Fatalf("expected 1 dead object freed, got %d", rt.Gc.FreeLen())
	}
}

func TestRuntimeStringsGrowRetirementWtfAndPauseFree(t *testing.T) {
	// Verify shared grow buffer retirement copies live strings out and drops dead grow buffers.
	rt := NewRuntime(8)
	bigBuf := string(make([]byte, ArenaRetire))
	gIdx := rt.Strings.ReuseGrow(bigBuf)
	rt.Strings.Arena = uint32(gIdx)

	liveStr := rt.Strings.Push("survivor", uint32(gIdx))
	deadStr := rt.Strings.Push("garbage", uint32(gIdx))
	wtfStr := rt.Strings.PushWtf("wtf-dead", []uint16{0xD800})
	_ = deadStr
	_ = wtfStr

	rt.Roots = func(visit func(Ref)) {
		visit(StrRef(liveStr))
	}

	rt.CollectFull()

	if rt.Strings.Arena != NoGrow {
		t.Fatalf("expected oversized arena to be retired, got %d", rt.Strings.Arena)
	}
	if rt.Strings.Bufs[liveStr].Grow != NoGrow {
		t.Fatalf("expected surviving string to own its text after retirement, got grow=%d", rt.Strings.Bufs[liveStr].Grow)
	}
	if !rt.Strings.HasFreeGrow() {
		t.Fatal("expected dead grow buffer to be returned to GrowFree")
	}
	if !rt.Strings.HasFreeWtf() {
		t.Fatal("expected dead WTF-16 slot to be returned to WtfFree")
	}

	// PauseFree should force new allocations to append rather than reuse freed slots.
	paused := rt.Strings.PauseFree()
	beforeLen := len(rt.Strings.Bufs)
	appended := rt.Strings.Push("builtin-append", NoGrow)
	if int(appended) != beforeLen {
		t.Fatalf("expected Push under PauseFree to append at %d, got %d", beforeLen, appended)
	}
	rt.Strings.ResumeFree(paused)
	if rt.Strings.BufsFreeLen() != 2 {
		t.Fatalf("expected 2 free strings restored after ResumeFree, got %d", rt.Strings.BufsFreeLen())
	}

	// FreeAtomSlot + InternAtom slow path reuse.
	rt.Strings.FreeAtomSlot()
	a := rt.Strings.InternAtom("42", liveStr)
	if rt.Strings.AtomIndex[a] != 42 {
		t.Fatalf("expected array index 42, got %d", rt.Strings.AtomIndex[a])
	}
	// ReleaseWtfBuilder recycles a builder slot.
	w := rt.Strings.ReuseWtf([]uint16{1, 2})
	rt.Strings.ReleaseWtfBuilder(int(w))
	if !rt.Strings.HasFreeWtf() {
		t.Fatal("expected released WTF builder slot to be free")
	}
}

func TestRuntimeIncrementalHeapTrimAndAuxTrim(t *testing.T) {
	// Allocate > 2 chunks of objects, plus > FullAuxShrinkFloor strings/atoms/cells/grow/wtf,
	// then drop almost everything and run CollectFull to verify tail truncation and shrinking.
	rt := NewRuntime(16)
	root := rt.Alloc(NewObj(nil, KindOrdinary))
	for i := 0; i < HeapChunk*3; i++ {
		rt.Alloc(NewObj(nil, KindOrdinary))
	}
	for i := 0; i < FullAuxShrinkFloor*5; i++ {
		rt.NewCell(UndefValue())
		s := fmt.Sprintf("k%d", i)
		sid := rt.Strings.Push(s, NoGrow)
		rt.Strings.InternAtom(s, sid)
	}
	for i := 0; i < GrowShrinkFloor*5; i++ {
		rt.Strings.Grow = append(rt.Strings.Grow, "x")
		rt.Strings.Wtf = append(rt.Strings.Wtf, []uint16{uint16(i + 1)})
		rt.Strings.ReleaseWtfBuilder(len(rt.Strings.Wtf) - 1)
	}

	rt.Roots = func(visit func(Ref)) {
		visit(ObjRef(root))
	}

	chunksBefore := rt.Heap.ChunkCount()
	if chunksBefore < 3 {
		t.Fatalf("expected at least 3 chunks before trim, got %d", chunksBefore)
	}

	rt.CollectFull()

	if rt.Heap.ChunkCount() != 1 {
		t.Fatalf("expected heap trimmed down to 1 chunk, got %d", rt.Heap.ChunkCount())
	}
	if rt.Heap.Len() != 1 {
		t.Fatalf("expected heap truncated to 1 live object, got %d", rt.Heap.Len())
	}
	if len(rt.Cells) != 0 {
		t.Fatalf("expected cells tail truncated to 0, got %d", len(rt.Cells))
	}
	if len(rt.Strings.Bufs) != 0 {
		t.Fatalf("expected strings tail truncated to 0, got %d", len(rt.Strings.Bufs))
	}
	if len(rt.Strings.AtomStr) != 0 {
		t.Fatalf("expected atoms tail truncated to 0, got %d", len(rt.Strings.AtomStr))
	}
	if len(rt.Strings.Wtf) != 0 {
		t.Fatalf("expected wtf tail truncated to 0, got %d", len(rt.Strings.Wtf))
	}
	if cap(rt.Cells) > FullAuxShrinkFloor {
		t.Fatalf("expected cells capacity shrunk to <= %d, got %d", FullAuxShrinkFloor, cap(rt.Cells))
	}
}

func TestRuntimePacingPointIdleLiveExitAndDoomed(t *testing.T) {
	// Exercise Point, Idle, LiveExit, StepBounded, IsDoomed, and InSweepPast.
	rt := NewRuntime(16)
	live := rt.Alloc(NewObj(nil, KindOrdinary))
	dead := rt.Alloc(NewObj(nil, KindOrdinary))
	deadStr := rt.Strings.Push("doomed-str", NoGrow)

	rt.Roots = func(visit func(Ref)) {
		visit(ObjRef(live))
	}

	// Start a cycle and step through mark into SweepWeak/Sweep to inspect IsDoomed.
	rt.StartForTest()
	rt.Gc.debt = MaxWork
	rt.step() // finishes mark -> enters Sweep
	if rt.Gc.Phase() != PhaseSweep {
		t.Fatalf("expected PhaseSweep, got %v", rt.Gc.Phase())
	}
	if !rt.IsDoomed(ObjValue(dead)) {
		t.Fatal("expected dead object to be doomed during sweep")
	}
	if !rt.IsDoomed(StrValue(deadStr)) {
		t.Fatal("expected dead string to be doomed during sweep")
	}
	if rt.IsDoomed(ObjValue(live)) {
		t.Fatal("expected live object not to be doomed")
	}
	if rt.IsDoomed(BigValue(dead, false)) {
		t.Fatal("expected inline BigInt not to be doomed")
	}

	// Finish sweep via Point() after requesting a step.
	rt.request()
	if !rt.Pending() || !rt.SuspendWanted {
		t.Fatal("expected Pending() and SuspendWanted after request")
	}
	rt.Gc.debt = MaxWork
	if !rt.Point() {
		t.Fatal("expected Point() to return true when collector owns SuspendWanted")
	}
	if rt.SuspendWanted {
		t.Fatal("expected SuspendWanted to be cleared once cycle returned to Idle")
	}
	if !rt.IsDoomed(ObjValue(dead)) {
		t.Fatal("expected freed object to remain doomed")
	}

	// Exercise Idle() when enough new slots accumulate.
	for i := 0; i < IdleRoom+10; i++ {
		rt.Alloc(NewObj(nil, KindOrdinary))
	}
	rt.Idle()
	if rt.Gc.Phase() != PhaseIdle || rt.Used() != 1 {
		t.Fatalf("expected Idle() to reclaim dead objects, phase=%v used=%d", rt.Gc.Phase(), rt.Used())
	}

	// Exercise LiveExit() and StepBounded().
	usedBefore := rt.Used()
	for i := 0; i < IdleRoom+10; i++ {
		rt.Alloc(NewObj(nil, KindOrdinary))
	}
	rt.LiveExit(usedBefore)
	for rt.Gc.Phase() != PhaseIdle {
		rt.StepBounded()
	}
	if rt.Used() != 1 {
		t.Fatalf("expected LiveExit + StepBounded to reclaim dead objects, used=%d", rt.Used())
	}

	// Busy callback must prevent GC steps.
	rt.Busy = func() bool { return true }
	rt.CollectFull()
	rt.Idle()
	rt.StepBounded()
	rt.LiveExit(0)
	rt.Busy = nil
}
