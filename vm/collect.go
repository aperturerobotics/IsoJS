package vm

import (
	mbits "math/bits"
	"slices"
)

// gcState is the collector's state on a VM. A collection marks what the
// roots reach (mark.go) at a safe point: a loop back-edge or the top of the
// drive loop, at the native depth a host entry declared safe. At that depth
// no native is between the host and the interpreter, so every reference the
// program can still use is in a root and none sits only in a Go local.
//
// A collection then sweeps: every object slot, string slot and closure cell
// the mark missed is cleared and put on its table's free list, which the
// allocators take from before they grow. The sweep is eager, one pass over
// each table per collection; the allocation trigger keeps that pass
// proportional to the allocation since the last one. In ruin mode, for tests, a collection
// instead overwrites what it missed so a missed root shows as a wrong
// result or a failed mark rather than as one object turning into another.
type gcState struct {
	// host is set while HostSafe runs.
	host bool
	// safe is one more than the native depth at which a collection may
	// run, or zero when no host entry in progress declared one.
	safe int
	// held counts the Go frames in progress that keep Values in locals
	// across a nested run at their own native depth: HostUnsafe bodies and
	// generator resumes. While it is nonzero no host entry declares a safe
	// depth, so a hook the run calls cannot declare one beneath them.
	held int
	// wanted is set while a collection is requested; the next safe point
	// runs it.
	wanted bool
	// overCeiling is set when a heap check found the debt past the
	// ceiling and requested a collection in place of a measure; the next
	// check still past it measures in place. A measure clears it.
	overCeiling bool
	// stress requests a new collection as each one ends, so the next safe
	// point past the stress gap collects.
	stress bool
	// ruin makes a collection ruin what it missed instead of freeing it.
	ruin bool
	// ruinedObjs and ruinedStrs have a bit set for each slot a ruin
	// collection already ruined. Ruin mode reuses no slot, so a ruined
	// slot stays dead, and the next ruin skips it instead of walking every
	// slot the run ever allocated.
	ruinedObjs, ruinedStrs []uint64
	// ruinedCells is the same for closure cells. A ruined cell reads as
	// uninitialized, and a later mark that reaches it fails.
	ruinedCells []uint64
	// runs counts the collections that completed.
	runs int
	// err is the first failed mark: a payload with no tracer, or a root
	// that reached a ruined slot. A failed mark frees nothing, and no
	// collection runs after it.
	err error
	// job counts the jobs run so far, a program's or module's body among
	// them. A WeakRef read in the current one keeps its target.
	job uint64
	// objs and strs are the arena allocation clocks at the last
	// collection, and stressObjs and stressStrs the allocations either
	// arena must make since then before a stressed safe point collects
	// again: one, or a 32nd of what that collection kept, so stress marks
	// at most about 32 slots per allocation and a growing heap does not
	// make it quadratic.
	objs, strs             uint64
	stressObjs, stressStrs uint64
	// nextObjs and nextStrs are the allocation clocks at which collectDue
	// requests the next collection; zero until the first check sets them.
	nextObjs, nextStrs uint64
	// nextCells is the count of closure cells in use at which collectDue
	// requests the next collection; the first check sets it.
	nextCells int
	// baseObjs and baseStrs are the slots the template made, the built-ins
	// of a cloned VM, which the measure counts nothing for; zero for a VM
	// that was not cloned.
	baseObjs Id
	baseStrs StrID
	// scratch keeps the last mark's bit sets and emptied work lists, so a
	// collection allocates only when the heap outgrows the previous one.
	// Vm.Clone builds a new gcState, so no two VMs share it.
	scratch liveScratch
}

// gcRecheck is the step budget while a collection is wanted: a back-edge
// at the safe depth reaches the safe point within this many steps, and a
// stretch at a deeper depth pays one budget check per this many steps.
const gcRecheck = 64

// gcMinGap is the fewest allocations of one arena between collections, so
// a small heap does not collect at every budget check. Each collection marks
// the realm's few thousand slots whatever the program keeps, and every
// allocation past the live set before the first collection takes a fresh
// slot. At 1<<15 on forge, object_alloc took 39% fewer bytes and 6% fewer
// cycles than at 1<<16 with the other benches flat; at 1<<14 string_build
// took 6% more cycles from the extra marks.
const gcMinGap = 1 << 15

// freedSlot is the payload of an object slot a collection ruined.
type freedSlot struct{}

// freedText is the text of a string slot a collection ruined.
const freedText = "�freed by the isojs collector�"

// HostSafe runs f, in which the host promises to keep no Value in a Go
// local across a call into the VM unless the VM roots it: a promise it
// passes to DriveUntil or RunJobsUntil, or one AddRoots reports. Inside f,
// a Call, Drive, DriveUntil, RunJobs or RunJobsUntil the host makes runs
// at a safe depth, so the collector may run there. A host that never calls
// HostSafe never collects.
func (v *Vm) HostSafe(f func()) {
	prev := v.gc.host
	v.gc.host = true
	defer func() { v.gc.host = prev }()
	f()
}

// HostUnsafe runs f with the promise HostSafe made suspended: a call into
// the VM inside f declares no safe depth, so no collection runs until f
// returns. A host that keeps Values in Go locals across calls into the VM
// runs that stretch in HostUnsafe instead of rooting each one.
//
// It also withdraws the safe depth an entry in progress declared: the VM
// calls the host's OnLaunch and OnSettle hooks at native depth zero, where
// that depth still matches, so a call into the VM from a hook would
// otherwise reach safe points while the hook's Go locals hold Values. A
// HostSafe nested inside f declares nothing either.
func (v *Vm) HostUnsafe(f func()) {
	prev := v.holdLocals()
	defer v.releaseLocals(prev)
	f()
}

// holdLocals starts a stretch in which the Go caller keeps Values in locals
// across nested runs at its own native depth: it withdraws the declared
// safe depth and keeps any host entry from declaring one, and returns the
// depth to restore. releaseLocals ends the stretch.
func (v *Vm) holdLocals() int {
	prev := v.gc.safe
	v.gc.safe = 0
	v.gc.held++
	return prev
}

// releaseLocals ends the stretch holdLocals started, restoring prev.
func (v *Vm) releaseLocals(prev int) {
	v.gc.held--
	v.gc.safe = prev
}

// enterSafe declares that code the caller runs at native depth inner is at
// a safe point, when the host called it inside HostSafe with no native and
// no interpreter loop on the Go stack, and returns the declaration to restore
// once the entry returns. A coroutine the drive loop resumes also runs at
// native depth zero, so runDepth is what tells the host's call from one an
// instruction makes with its operands popped into Go locals.
func (v *Vm) enterSafe(inner int) int {
	prev := v.gc.safe
	if v.gc.host && v.nativeDepth == 0 && v.runDepth == 0 && v.gc.held == 0 {
		v.gc.safe = inner + 1
	}
	return prev
}

// deferToBackEdge runs after a call's step charge settled the budget. A
// call is not a safe point, and with one call per loop iteration the
// refilled budget would always run out at the call and never at the
// back-edge, so the loop would run to the object limit without
// collecting. While a collection is wanted at a depth where one can run,
// it lowers the budget to one step so the next back-edge settles it.
// Under a native no safe point can run, so it leaves the budget alone
// there rather than settle it at every step.
func (v *Vm) deferToBackEdge() {
	if v.gc.wanted && v.nativeDepth+1 == v.gc.safe {
		v.budgetSoon()
	}
}

// restartClocks starts the collection trigger afresh from the arenas'
// current allocation clocks, for a restore that rebuilt the arenas.
func (v *Vm) restartClocks() {
	v.gc.objs, v.gc.strs = v.Heap.clock(), v.Atoms.clock()
	v.gc.nextObjs, v.gc.nextStrs = 0, 0
	v.gc.ruinedObjs, v.gc.ruinedStrs, v.gc.ruinedCells = nil, nil, nil
}

// StressCollect makes the safe points from now on collect as often as
// stressGap allows, for tests that prove the roots complete.
// With ruin set, a collection ruins what it missed instead of freeing it.
func (v *Vm) StressCollect(ruin bool) {
	v.gc.stress, v.gc.ruin = true, ruin
	v.requestCollect()
}

// CollectStats returns how many collections completed and the first
// failed mark, if any.
func (v *Vm) CollectStats() (runs int, err error) {
	return v.gc.runs, v.gc.err
}

// CollectBetweenRuns reclaims temporary values before a persistent session
// starts its next run, even when Limits.Collect disables collection during
// execution. Call it inside HostSafe, with all retained host values rooted.
// An allocator is not a safe point: even at the interpreter's safe depth an
// opcode may hold the only reference to a value in a Go local.
func (v *Vm) CollectBetweenRuns() {
	// Nested runs and callbacks can still have unrooted values on the Go stack.
	if !v.gc.host || v.gc.held != 0 || v.gc.safe != 0 || v.nativeDepth != 0 || len(v.Frames) != 0 {
		return
	}
	if v.gc.err != nil || v.Fatal != nil || v.gc.ruin {
		return
	}

	// Charge a sweep to a quarter of either arena in allocations, including reused
	// slots. Unlike collectGap this gap never shrinks with remaining space:
	// a nearly full live set must not trigger a scan on every small call. Text
	// work makes strings and few objects, so each arena has its own gap.
	gap := func(slots, limit int) uint64 {
		return uint64(max(min(gcMinGap, limit/4), slots/4, 1))
	}
	if v.Heap.clock()-v.gc.objs < gap(v.Heap.Len(), v.caps.objects) &&
		v.Atoms.clock()-v.gc.strs < gap(v.Atoms.Len()-v.Atoms.holes, v.caps.strings) {
		// Snapshots preserve slot numbers but not free lists. Rebuild them on
		// the first run after restoring an arena under pressure.
		if v.gc.nextObjs != 0 || v.Heap.Live() < v.caps.objects/2 {
			return
		}
	}
	v.collect()
}

// collectDue requests a collection once either arena has allocated its gap
// since the last one, the closure cells in use have outgrown theirs, or the
// accessor table is due for compaction. budgetOut calls it when Limits.Collect
// is set, so an allocation pays only its clock increment.
func (v *Vm) collectDue() {
	// Start each gap at the first check, then compare.
	if v.gc.nextObjs == 0 {
		v.gc.nextObjs = v.Heap.clock() + gcMinGap
		v.gc.nextStrs = v.Atoms.clock() + gcMinGap
		v.gc.nextCells = v.cellsInUse() + gcMinGap
	}
	if !v.gc.wanted && (v.cellsInUse() >= v.gc.nextCells || v.Heap.clock() >= v.gc.nextObjs || v.Atoms.clock() >= v.gc.nextStrs || v.Heap.accessorsDue()) {
		v.requestCollect()
	}
}

// requestCollect asks the next safe point to collect. It lowers the step
// budget so the next back-edge settles it.
func (v *Vm) requestCollect() {
	if v.gc.err != nil {
		return
	}
	v.gc.wanted = true
	v.budgetSoon()
}

// budgetSoon lowers the step budget to one step, so the next budget
// check runs budgetOut, moving budgetStart with it so the steps spent so
// far are charged unchanged.
func (v *Vm) budgetSoon() {
	if d := v.budget - 1; d > 0 {
		v.budget -= d
		v.budgetStart -= d
	}
}

// safePoint runs a wanted collection when the interpreter is at the
// declared safe depth. Callers test gc.wanted first, so the call costs
// nothing while no collection is wanted.
func (v *Vm) safePoint() {
	if v.nativeDepth+1 != v.gc.safe {
		return
	}
	if v.gc.stress && v.Heap.clock()-v.gc.objs < v.gc.stressObjs && v.Atoms.clock()-v.gc.strs < v.gc.stressStrs && !v.heapOver() {
		return
	}
	v.collect()
}

// collect marks from the roots, then frees or ruins every slot the mark
// missed and sets the next trigger. It reads each live slot once and
// writes each dead slot once.
func (v *Vm) collect() {
	// Take the request, then mark; a failed mark frees nothing and stops
	// the collector.
	v.gc.wanted = v.gc.stress
	v.forInSpare, v.entriesSpare = NoID, nil
	live, err := v.markLive()
	if err != nil {
		v.gc.err = err
		v.gc.wanted, v.gc.stress = false, false
		return
	}

	// Record the collection, then drop the caches and weak entries that name
	// a slot the mark missed.
	v.gc.runs++
	v.gc.objs, v.gc.strs = v.Heap.clock(), v.Atoms.clock()
	v.enumKeys = enumCache{}
	v.dropDeadInterns(&live)
	v.pruneWeak(&live)

	// The meter takes the measure only when its debt asked for one, as
	// psychoscript's heap_point measures only when due (heap.rs 374): a
	// collection the arenas' pacing or stress requested frees garbage but
	// leaves the debt to grow, so the pacing never moves the point where a
	// heap limit ends the run.
	if v.heapOver() {
		v.measureHeap(live.bytes)
	}
	if v.gc.ruin {
		objs, strs := v.ruin(&live)
		v.Heap.compactAccessors()
		v.gc.stressObjs, v.gc.stressStrs = stressGap(objs), stressGap(strs)
		return
	}

	// Free what the mark missed, then allow each arena as many allocations
	// as it keeps live, capped at half its headroom below its limit. Cells
	// have no limit, so their gap has no cap.
	objs, strs := v.sweep(&live)
	v.Heap.compactAccessors()
	v.gc.scratch.keep(&live)
	v.gc.nextCells = v.cellsInUse() + max(v.cellsInUse(), gcMinGap)
	v.gc.stressObjs, v.gc.stressStrs = stressGap(objs), stressGap(strs)
	v.gc.nextObjs = v.Heap.clock() + collectGap(objs, v.caps.objects)
	v.gc.nextStrs = v.Atoms.clock() + collectGap(strs, v.caps.strings)
}

// measureHeap resets the heap meter's debt to the live bytes a mark
// measured, and ends the run when even those exceed the limit. A run
// that keeps its live bytes near the limit collects once per the
// headroom left allocated, which is the price of failing only on what
// is still reachable.
func (v *Vm) measureHeap(live uint64) {
	v.gc.overCeiling = false
	if m := v.HeapMeter; m != nil {
		m.Debt, m.Measured = live, live
		if m.Limit > 0 && live > m.Limit {
			v.OutOfMemory()
		}
	}
}

// measureInPlace measures the live heap from inside a built-in, as
// psychoscript's heap_point does at a budget point: a mark that frees
// nothing, so the Values a native holds in Go locals, which no root
// names, are safe; they go unmeasured, as psychoscript's Rust locals do,
// until a root holds them. A failed mark stops the collector, as in
// collect.
func (v *Vm) measureInPlace() {
	// Mark, hand the bit sets back for the next mark, then measure.
	live, err := v.markLive()
	if err != nil {
		v.gc.err = err
		v.gc.wanted, v.gc.stress = false, false
		return
	}
	v.gc.scratch.keep(&live)
	v.measureHeap(live.bytes)
}

// heapBodyEnd measures the heap once more as a body returns val, as
// psychoscript's heap_body_end does (heap.rs 384): with the body's
// bindings still on the stack and val among them. A built-in's measure
// in place can leave out values it then hands to the program, so the
// debt alone does not show the heap is within the limit here, and nor
// does it for source literals, which charge nothing when loaded but count
// once a binding holds them. It runs under any heap limit, as
// psychoscript's does, and costs a mark of the live heap per program,
// module or REPL body.
func (v *Vm) heapBodyEnd(val Value) {
	// Measure only under a limit and a working collector, with val
	// rooted.
	m := v.HeapMeter
	if v.Fatal != nil || m == nil || m.Limit == 0 || v.gc.err != nil {
		return
	}
	v.push(val)
	v.measureInPlace()
	v.Stack = v.Stack[:len(v.Stack)-1]
}

// hasOuterEntry reports whether an enclosing call frame is also a top-level
// entry body, such as an outer ES module evaluating nested imports.
func (v *Vm) hasOuterEntry() bool {
	for i := len(v.Frames) - 2; i >= 0; i-- {
		if v.Frames[i].Func != nil && v.Frames[i].Func.IsEntry {
			return true
		}
	}
	return false
}

// heapOver reports whether the heap meter's debt is past its limit, so a
// collection must measure before stress pacing may defer one.
func (v *Vm) heapOver() bool {
	m := v.HeapMeter
	return m != nil && m.Limit > 0 && m.Debt > m.Limit
}

// heapCeiling is the debt at which the heap meter ends the run. While a
// collection can run, that is twice the limit: debt past the limit
// requests one, whose measure decides, and the ceiling bounds what a
// stretch with no safe point, such as a native's callbacks, allocates
// before it.
func (v *Vm) heapCeiling(m *HeapMeter) uint64 {
	if v.Limits.Collect && v.gc.safe != 0 && v.gc.err == nil {
		return satAdd(m.Limit, m.Limit)
	}
	return m.Limit
}

// collectGap is how many allocations an arena with live slots in use may
// make before the next collection: at least gcMinGap and at least live,
// so a mark's cost is at most one slot visit per allocation, but at most
// half of what is left below limit, so a heap of garbage collects before
// it reaches the limit.
func collectGap(live, limit int) uint64 {
	return uint64(max(min(max(live, gcMinGap), (limit-live)/2), 1))
}

// stressGap is the allocations a stressed arena with live slots in use
// makes before the next stressed collection.
func stressGap(live int) uint64 {
	return uint64(max(live>>5, 1))
}

// cellsInUse is how many closure cells are not on the free list.
func (v *Vm) cellsInUse() int { return len(v.Cells) - len(v.freeCells) }

// CellsLive returns the number of closure cells currently in use.
func (v *Vm) CellsLive() int { return v.cellsInUse() }

// CollectNow runs one full mark-and-sweep cycle when called inside HostSafe at
// top level with no frames or native re-entry active.
func (v *Vm) CollectNow() {
	if !v.gc.host || v.gc.held != 0 || v.gc.safe != 0 || v.nativeDepth != 0 || len(v.Frames) != 0 {
		return
	}
	if v.gc.err != nil || v.Fatal != nil || v.gc.ruin {
		return
	}
	v.collect()
}

// MeasureLiveBytes marks reachable objects without sweeping and returns the
// measured live heap bytes.
func (v *Vm) MeasureLiveBytes() uint64 {
	if v.gc.err != nil {
		return 0
	}
	live, err := v.markLive()
	if err != nil {
		v.gc.err = err
		v.gc.wanted, v.gc.stress = false, false
		return 0
	}
	v.gc.scratch.keep(&live)
	return live.bytes
}

// sweepCells resets every closure cell live does not hold to uninitialized
// and rebuilds the free list from them, highest index first.
func (v *Vm) sweepCells(live *liveSet) {
	n := len(v.Cells)
	v.freeCells = slices.Grow(v.freeCells[:0], n-liveCount(live.cells))
	forDead(live.cells, n, func(i int) {
		v.Cells[i] = UninitValue()
		v.freeCells = append(v.freeCells, uint32(i))
	})
}

// sweep clears every object slot, string slot and cell live does not hold,
// rebuilds the free lists from them, moves each arena's clock base by its
// list's growth so the allocation clocks run on, drops the string caches
// keyed by a cleared slot, and returns how many slots of each arena stay in use. A slot that
// was already free is unreached too, so it is cleared again and relisted,
// which keeps the lists free of duplicates without a mark of their own.
// A built-in below the base marks stays even when unreached, since the
// measure counts its slot nothing and a program must not reuse it.
// It visits the dead slots by scanning the live bits a word at a time and
// sizes each list once from their count.
func (v *Vm) sweep(live *liveSet) (objs, strs int) {
	// Objects, highest id first so the lowest is popped first.
	h := &v.Heap
	n := h.Len()
	was := len(h.free)
	h.free = slices.Grow(h.free[:0], n-liveCount(live.objs))
	forDead(live.objs, n, func(i int) {
		if Id(i) < v.gc.baseObjs {
			return
		}
		clearObj(h.objs.At(i))
		h.free = append(h.free, Id(i))
	})
	h.clockBase += uint64(len(h.free) - was)

	// Strings the same way.
	st := &v.Atoms
	ns := st.bufs.Len()
	was = len(st.free)
	st.free = slices.Grow(st.free[:0], ns-liveCount(live.strs))
	forDead(live.strs, ns, func(i int) {
		if StrID(i) < v.gc.baseStrs || st.inHole(i) {
			return
		}
		clearStr(st.bufs.At(i))
		st.free = append(st.free, StrID(i))
	})
	st.clockBase += uint64(len(st.free) - was)
	v.dropStringCaches(live)
	v.sweepCells(live)
	return n - len(h.free), st.Live()
}

// liveCount is how many bits of bits are set; the mark sets none past
// the arena.
func liveCount(bits []uint64) int {
	c := 0
	for _, w := range bits {
		c += mbits.OnesCount64(w)
	}
	return c
}

// forDead calls f with each of the first n slot indices whose bit in live
// is clear, highest first. A word with every bit set costs one compare.
func forDead(live []uint64, n int, f func(i int)) {
	for w := len(live) - 1; w >= 0; w-- {
		dead := ^live[w]
		if rest := n - w*64; rest < 64 {
			dead &= 1<<rest - 1
		}
		for dead != 0 {
			b := 63 - mbits.LeadingZeros64(dead)
			dead &^= 1 << b
			f(w*64 + b)
		}
	}
}

// keptPropsCap is the largest property list capacity a dead slot keeps for
// the object that reuses it; a larger list is dropped so a free slot never
// pins more than a small literal's worth of memory.
const keptPropsCap = propSlabLen / 4

// clearObj resets a dead object slot to the zero object with a NoID
// prototype, so a walk of the arena that meets it ends there. It keeps the
// capacity of a small property list, emptied, so the object that reuses the
// slot fills it instead of carving a new one; this is sound because a
// property list belongs to one object (Vm.Clone copies lists, and nothing
// else keeps the slice), and Prop holds no Go pointer, so the kept list
// retains no garbage. It writes each pointer field only when it changes: a
// slot that was already free costs no pointer write, and the rest skip the
// bulk write barrier a whole struct store pays while Go's collector marks.
func clearObj(o *Obj) {
	// Reset the header, which holds no pointer.
	o.Proto, o.Kind, o.Contained, o.Flags = NoID, 0, false, 0

	// Drop the hash index and any large list, empty a small one in place.
	if o.Props.shared {
		o.Props.List = nil
		o.Props.index = nil
		o.Props.shared = false
	} else {
		if o.Props.index != nil {
			o.Props.index = nil
		}
		if cap(o.Props.List) > keptPropsCap {
			o.Props.List = nil
		} else if len(o.Props.List) != 0 {
			o.Props.List = o.Props.List[:0]
		}
	}
	o.Props.Shape = 0

	// Drop the elements and the payload, which other values may share.
	if o.Items != nil {
		o.Items = nil
	}
	if o.Payload != nil {
		o.Payload = nil
	}
}

// clearStr resets a dead string slot to the empty flat string, writing
// its text only when it has one.
func clearStr(e *StrEntry) {
	if e.Text != "" {
		e.Text = ""
	}
	e.Left, e.Right, e.ByteLen, e.meta = 0, 0, 0, 0
}

// ruin overwrites every object, string and cell slot live does not hold,
// drops the string caches keyed by a dead slot, and returns how many object
// and string slots the mark reached.
func (v *Vm) ruin(live *liveSet) (objs, strs int) {
	// Objects keep their kind, so code that reads a payload by kind panics
	// on the ruined payload, and lose their prototype, so a lookup panics.
	n := v.Heap.Len()
	v.gc.ruinedObjs = forNewlyDead(live.objs, v.gc.ruinedObjs, n, func(i int) {
		o := v.Heap.objs.At(i)
		*o = Obj{Proto: NoID, Kind: o.Kind, Payload: &freedSlot{}}
	})

	// Strings read as freedText, which no conformance case expects.
	st := &v.Atoms
	st.unshareSealedChunks()
	ns := st.bufs.Len()
	v.gc.ruinedStrs = forNewlyDead(live.strs, v.gc.ruinedStrs, ns, func(i int) {
		if !st.inHole(i) {
			*st.bufs.At(i) = StrEntry{Text: freedText, ByteLen: uint32(len(freedText))}
		}
	})
	v.dropStringCaches(live)

	// No ruined slot is reused, so drop the free ones a restore listed. Live
	// grows by as many, so the clock's base moves back.
	st.clockBase -= uint64(len(st.free))
	st.free = nil

	// Cells read as uninitialized, and none is reused.
	v.freeCells = nil
	v.gc.ruinedCells = forNewlyDead(live.cells, v.gc.ruinedCells, len(v.Cells), func(i int) {
		v.Cells[i] = UninitValue()
	})
	return liveCount(live.objs), liveCount(live.strs)
}

// forNewlyDead calls f with each of the first n slots whose bit is clear
// in live and in done, sets their bits in done, and returns done grown to
// cover n slots. A word whose slots are all live or already done costs
// one compare.
func forNewlyDead(live, done []uint64, n int, f func(i int)) []uint64 {
	// Grow done to the arena, then visit each word's new dead bits.
	words := (n + 63) / 64
	for len(done) < words {
		done = append(done, 0)
	}
	for w := range words {
		var lw uint64
		if w < len(live) {
			lw = live[w]
		}
		dead := ^lw &^ done[w]
		if rest := n - w*64; rest < 64 {
			dead &= 1<<rest - 1
		}
		done[w] |= dead
		for dead != 0 {
			b := mbits.TrailingZeros64(dead)
			dead &= dead - 1
			f(w*64 + b)
		}
	}
	return done
}

// dropDeadInterns drops from the BigInt intern table every object the
// mark did not reach, so a later BigInt of the same value allocates anew
// rather than reusing a slot the sweep frees. The table holds entries
// weakly because a program making many distinct BigInts would otherwise
// keep every one alive and re-mark them all at each collection. It costs
// one pass over the table, which holds at most the BigInts live at the
// last mark plus those made since.
func (v *Vm) dropDeadInterns(live *liveSet) {
	for k, id := range v.bigints {
		if !live.hasObj(id) {
			delete(v.bigints, k)
		}
	}
}

// pruneWeak drops from every reached weak holder what names an object the mark
// did not reach, before the sweep frees the id for another object: a weak
// collection's entry, a WeakRef's target and a FinalizationRegistry's
// registration, whose cleanup it queues. The values a cleanup receives are
// marked already, since the registry holds them. No iterator walks a weak
// collection, so its table may compact here. It costs one pass over each
// table and registry, and over the WeakRefs that waited for the mark's end.
func (v *Vm) pruneWeak(live *liveSet) {
	for _, t := range live.weak {
		t.prune(live.hasObj)
	}
	for _, d := range live.refs {
		if !live.hasObj(d.Target) {
			d.Target = NoID
		}
	}
	for _, d := range live.registries {
		d.prune(live.hasObj)
		v.queueCleanup(d)
	}
}

// nextJob tells the collector that the job that was running has ended, so the
// targets its WeakRefs kept may go. A native that drains the queue calls it
// inside the job that called the native, which goes on, so there it does
// nothing.
func (v *Vm) nextJob() {
	if v.nativeDepth == 0 && v.runDepth == 0 && v.gc.held == 0 {
		v.gc.job++
	}
}

// dropStringCaches forgets the extensible buffer, the decoded units and
// the cached key atoms when the string they belong to was not reached.
func (v *Vm) dropStringCaches(live *liveSet) {
	// Each cache drops what names a string the mark did not reach.
	st := &v.Atoms
	if st.hasExt && !live.hasStr(st.extID) {
		st.ext, st.hasExt = nil, false
	}
	st.lastUnits.drop(live)
	st.matchUnits.drop(live)
	st.dropKeyAtoms(live)
}
