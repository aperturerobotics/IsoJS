package collector

import "time"

// Runtime coordinates the incremental mark-sweep collector across Heap, Gc,
// StringTable, and closure Cells.
type Runtime struct {
	// Heap is the object heap.
	Heap *Heap
	// Gc is the collector state.
	Gc *Gc
	// Strings is the string table.
	Strings *StringTable
	// Cells holds the closure cells.
	Cells []Value
	// SnapshotBase records how much of each arena belongs to the snapshot base.
	SnapshotBase SnapshotBase
	// Stats receives heap accounting, or nil when none is kept.
	Stats *HeapStats
	// SuspendWanted asks the host to suspend at the next safe point.
	SuspendWanted bool

	// Busy reports whether unrooted host/native values temporarily prevent GC steps.
	Busy func() bool
	// Roots visits all live root references at the start of a collection cycle.
	Roots func(visit func(Ref))
	// OnSweepObj is an optional hook invoked just before a white object slot is freed.
	OnSweepObj func(id Id, o *Obj)
	// OnOOM is an optional hook invoked if object allocation reaches MaxObjects.
	OnOOM func()
}

// NewRuntime creates a Runtime with a fresh Heap, Gc, and StringTable.
func NewRuntime(heapCap int) *Runtime {
	return &Runtime{
		Heap:    WithCapacity(heapCap),
		Gc:      New(),
		Strings: NewStringTable(),
	}
}

// Alloc allocates a new object in the heap, taking the fast append path below
// ObjLimit or reusing a freed slot via GcAlloc.
func (r *Runtime) Alloc(o Obj) Id {
	// Fast path: append directly when below the allocation limit.
	if r.Heap.Len() < r.Gc.ObjLimit {
		id := Id(r.Heap.Len())
		r.Heap.Push(o)
		return id
	}
	if id, ok := r.GcAlloc(); ok {
		r.Heap.Put(int(id), o)
		return id
	}
	id := Id(r.Heap.Len())
	r.Heap.Push(o)
	return id
}

// GcAlloc handles object allocation past ObjLimit: counts debt, reuses a freed
// slot colored for the active phase (or prepares a new tail slot), and polls pacing.
func (r *Runtime) GcAlloc() (Id, bool) {
	// Record allocation debt and pop a reusable slot from trim or the free list.
	r.Gc.debt++
	phase := r.Gc.phase
	var (
		id Id
		ok bool
	)
	if r.Gc.trim != nil {
		id, ok = r.Gc.trim.take(&r.Gc.free, r.Heap.marks.color)
	} else if n := len(r.Gc.free); n > 0 {
		id = r.Gc.free[n-1]
		r.Gc.free = r.Gc.free[:n-1]
		ok = true
	}

	// Reuse the freed slot, or grow the heap past its limit.
	if ok {
		r.Heap.marks.color[id] = reusedColor(phase, int(id), r.Gc.objSweepAt, ColorBlack)
		if r.Gc.recording {
			r.Gc.made = append(r.Gc.made, id)
		}
	} else {
		if r.Heap.Len() >= MaxObjects && r.OnOOM != nil {
			r.OnOOM()
		}
		// New tail allocations sit past objSweepEnd, so the active sweep skips them.
		switch phase {
		case PhaseMark:
			r.Heap.marks.color = append(r.Heap.marks.color, ColorBlack)
		case PhaseSweep:
			r.Heap.marks.color = append(r.Heap.marks.color, ColorWhite)
		}
	}

	// Poll the collector and return the slot.
	r.Poll()
	return id, ok
}

// ShadeBig is the BigInt interner barrier: a cached heap BigInt handed out
// during an active cycle survives the cycle.
func (r *Runtime) ShadeBig(id Id) {
	// Shade white BigInt slots that have not yet passed the active sweep cursor.
	i := int(id)
	var unswept bool
	switch r.Gc.phase {
	case PhaseIdle:
		unswept = false
	case PhaseMark:
		unswept = true
	case PhaseSweep:
		unswept = i >= r.Gc.objSweepAt && i < r.Gc.objSweepEnd
	}
	if unswept && i < len(r.Heap.marks.color) && r.Heap.marks.color[i] == ColorWhite {
		r.Heap.marks.color[i] = ColorBlack
	}
}

// ShadeAtom shades an atom stored into root tables during an active cycle.
func (r *Runtime) ShadeAtom(a Atom) {
	if r.Gc.phase != PhaseIdle {
		r.Strings.ShadeAtom(a)
	}
}

// NewCell allocates a closure cell holding v, taking the fast append path below
// CellLimit or reusing a freed cell via GcNewCell.
func (r *Runtime) NewCell(v Value) uint32 {
	// Fast path: append directly when below CellLimit.
	if len(r.Cells) < r.Gc.CellLimit {
		c := uint32(len(r.Cells))
		r.Cells = append(r.Cells, v)
		return c
	}
	c := r.GcNewCell()
	r.Cells[c] = v
	return c
}

// GcNewCell handles closure cell allocation past CellLimit.
func (r *Runtime) GcNewCell() uint32 {
	// Account for allocation debt and reuse a freed cell slot if available.
	r.Gc.debt++
	var (
		c  uint32
		ok bool
	)
	if gc := r.Strings.Gc.GetMut(); gc != nil && gc.auxTrim != nil && gc.auxTrim.kind == auxCells {
		c, ok = gc.auxTrim.cells.take(&r.Gc.cellFree, func(i int) bool {
			return i < len(r.Gc.cellColor) && r.Gc.cellColor[i] == ColorFree
		})
	} else if n := len(r.Gc.cellFree); n > 0 {
		c = r.Gc.cellFree[n-1]
		r.Gc.cellFree = r.Gc.cellFree[:n-1]
		ok = true
	}

	// Reuse a freed cell, or append a new one.
	if ok {
		r.Cells[c] = UndefValue()
		r.Gc.cellColor[c] = reusedColor(r.Gc.phase, int(c), r.Gc.cellSweepAt, ColorBlack)
	} else {
		c = uint32(len(r.Cells))
		r.Cells = append(r.Cells, UndefValue())
	}
	r.Poll()
	return c
}

// NewWeak enables weak-table tracing on the heap and registers a WeakMap or
// WeakSet allocated during marking so it is scanned and swept in the current cycle.
func (r *Runtime) NewWeak(id Id) {
	r.Heap.WeakEnabled = true
	if r.Heap.Marking {
		if r.Gc.weak == nil {
			r.Gc.weak = &Weak{}
		}
		r.Gc.weak.tables = append(r.Gc.weak.tables, id)
	}
}

// ShadeValue shades v during marking (Yuasa barrier for WeakMap reads and cell writes).
func (r *Runtime) ShadeValue(v Value) {
	// Only active during the mark phase.
	if !r.Heap.Marking {
		return
	}
	switch v.Kind {
	case ValueObj:
		idx := int(v.ID)
		if idx < len(r.Heap.marks.color) && r.Heap.marks.color[idx] == ColorWhite {
			r.Heap.marks.color[idx] = ColorGrey
			r.Heap.marks.grey = append(r.Heap.marks.grey, Id(v.ID))
		}
	case ValueBig:
		if v.OnHeap {
			idx := int(v.ID)
			if idx < len(r.Heap.marks.color) && r.Heap.marks.color[idx] == ColorWhite {
				r.Heap.marks.color[idx] = ColorGrey
				r.Heap.marks.grey = append(r.Heap.marks.grey, Id(v.ID))
			}
		}
	case ValueStr:
		r.Strings.MarkStr(StrId(v.ID))
	}
}

// CellWrite overwrites closure cell c with next, shading the previous value
// during marking so no snapshot-reachable reference is lost.
func (r *Runtime) CellWrite(c int, next Value) {
	if c < 0 || c >= len(r.Cells) {
		return
	}
	if r.Heap.Marking {
		r.ShadeValue(r.Cells[c])
	}
	r.Cells[c] = next
}

// Poll checks whether a collection step is due or refreshes per-arena allocation
// limits with equal shares of the remaining headroom before Trigger.
func (r *Runtime) Poll() {
	// Clear pending string-side notification and check active cycle debt first.
	if strGc := r.Strings.Gc.GetMut(); strGc != nil {
		strGc.Wanted = false
	}
	if r.Gc.phase != PhaseIdle {
		if Stress() || r.Gc.debt+r.Strings.Gc.Deref().Debt >= Step {
			r.request()
		}
		return
	}

	// Run a collection request when usage reaches the trigger.
	used := r.Used()
	if used >= r.Gc.trigger {
		r.Gc.ObjLimit = 0
		r.Gc.CellLimit = 0
		r.Strings.GcLimit = 0
		r.request()
		return
	}

	// Give each of the three arenas one-third of the remaining headroom.
	room := (r.Gc.trigger - used) / 3
	limit := func(length int, hasFree bool) int {
		if hasFree {
			return 0
		}
		return length + room
	}
	r.Gc.ObjLimit = min(limit(r.Heap.Len(), len(r.Gc.free) > 0), MaxObjects)
	r.Gc.CellLimit = limit(len(r.Cells), len(r.Gc.cellFree) > 0)
	strGc := r.Strings.Gc.Deref()
	stringsFree := len(strGc.Free) > 0 || len(strGc.AtomFree) > 0
	r.Strings.GcLimit = limit(len(r.Strings.Bufs), stringsFree)
}

func (r *Runtime) request() {
	r.Gc.requested = true
	if !r.SuspendWanted {
		r.SuspendWanted = true
		r.Gc.ownsSuspend = true
	}
}

// CellFreeLen returns free closure cells across cellFree and any active auxCells trim.
func (r *Runtime) CellFreeLen() int {
	if strGc := r.Strings.Gc.Deref(); strGc.auxTrim != nil && strGc.auxTrim.kind == auxCells {
		return strGc.auxTrim.cells.free
	}
	return len(r.Gc.cellFree)
}

// FreeCounts returns the current free object and free cell counts.
func (r *Runtime) FreeCounts() (int, int) {
	return r.Gc.FreeLen(), r.CellFreeLen()
}

// Used returns total live slots across objects, closure cells, and strings.
func (r *Runtime) Used() int {
	return r.Heap.Len() - r.Gc.FreeLen() +
		len(r.Cells) - r.CellFreeLen() +
		len(r.Strings.Bufs) - r.Strings.BufsFreeLen()
}

func (r *Runtime) isBusy() bool {
	return r.Busy != nil && r.Busy()
}

// Point runs one incremental collection step at a VM safe point if requested.
// Returns true when the collector alone owned SuspendWanted and cleared it.
func (r *Runtime) Point() bool {
	// Execute a pending step when the VM is not inside an unrooted native walk.
	if r.Gc.requested && !r.isBusy() {
		r.Gc.requested = false
		r.step()
	}
	if !r.Gc.ownsSuspend {
		return false
	}
	if !r.Gc.requested {
		r.Gc.ownsSuspend = false
		r.SuspendWanted = false
	}
	return true
}

// Idle runs a full collection cycle while waiting for the host if enough new
// slots have accumulated and the live set is small enough to finish quickly.
func (r *Runtime) Idle() {
	// Skip idle collection when busy, in stress mode, or outside idle thresholds.
	if r.isBusy() || Stress() {
		return
	}
	used := r.Used()
	if used > IdleMax {
		return
	}
	if r.Gc.phase == PhaseIdle && used < r.Gc.live+max(IdleRoom, r.Gc.live/2) {
		return
	}
	r.Gc.shrinkMode.Upgrade(ShrinkIdle)
	r.finishCycle()
}

// LiveExit performs bounded or near-capacity exit GC work at the end of a live
// session frame, avoiding stop-the-world stalls on normal frames.
func (r *Runtime) LiveExit(usedBefore int) {
	// Drain string-side notifications before inspecting thresholds.
	if r.isBusy() || Stress() {
		return
	}
	if r.Strings.Gc.Deref().Wanted {
		r.Poll()
	}
	used := r.Used()

	// Collect immediately when the arenas are nearly full.
	nearCap := func() bool {
		return (r.Heap.Len()-r.Gc.FreeLen() >= MaxObjects*3/4) ||
			r.Strings.AtLimit(MaxStrings*3/4)
	}
	if nearCap() && (r.Gc.phase != PhaseIdle || used >= r.Gc.live+IdleRoom) {
		wasRunning := r.Gc.phase != PhaseIdle
		r.Gc.shrinkMode.Upgrade(ShrinkIdle)
		r.finishCycle()
		if wasRunning && nearCap() {
			r.Gc.shrinkMode.Upgrade(ShrinkIdle)
			r.finishCycle()
		}
		return
	}

	// Step the collector once usage reaches the trigger.
	if used >= r.Gc.trigger {
		stepped := false
		if r.Gc.phase == PhaseIdle {
			burst := max(used-usedBefore, 0)
			r.Gc.requested = false
			r.Gc.shrinkMode.Upgrade(ShrinkIdle)
			r.step()
			stepped = true
			if r.Gc.phase != PhaseIdle && burst >= 2*Step {
				r.Gc.debt = burst - Step
			}
		}
		for r.Gc.phase != PhaseIdle && r.Gc.debt+r.Strings.Gc.Deref().Debt >= Step {
			r.Gc.requested = false
			r.Gc.shrinkMode.Upgrade(ShrinkIdle)
			r.step()
			stepped = true
		}
		if !stepped && r.Gc.phase != PhaseIdle && (r.Gc.requested || used <= IdleMax) {
			r.Gc.requested = false
			r.Gc.shrinkMode.Upgrade(ShrinkIdle)
			r.step()
		}
		r.clearSuspendIfIdle()
		return
	}

	// Run a step when one was requested or the idle room is used up.
	if r.Gc.requested ||
		(used <= IdleMax && (r.Gc.phase != PhaseIdle || used >= r.Gc.live+max(IdleRoom, r.Gc.live/2))) {
		r.Gc.shrinkMode.Upgrade(ShrinkIdle)
		r.runStep()
	}
}

func (r *Runtime) runStep() {
	r.Gc.requested = false
	r.step()
	r.clearSuspendIfIdle()
}

func (r *Runtime) clearSuspendIfIdle() {
	if !r.Gc.requested && r.Gc.ownsSuspend {
		r.Gc.ownsSuspend = false
		r.SuspendWanted = false
	}
}

// IsDoomed reports whether v refers to an already-freed slot or a white slot
// that will be reclaimed by the current sweep.
func (r *Runtime) IsDoomed(v Value) bool {
	// Check objects/heap-BigInts and strings against their active sweep windows.
	switch v.Kind {
	case ValueBig:
		if !v.OnHeap {
			return false
		}
		return r.isObjDoomed(int(v.ID))
	case ValueObj:
		return r.isObjDoomed(int(v.ID))
	case ValueStr:
		i := int(v.ID)
		if i >= len(r.Strings.Bufs) {
			return true
		}
		strGc := r.Strings.Gc.Deref()
		if i >= len(strGc.Color) {
			return false
		}
		c := strGc.Color[i]
		if c == ColorFree {
			return true
		}
		if c != ColorWhite {
			return false
		}
		switch strGc.phase {
		case PhaseIdle:
			return false
		case PhaseMark:
			return !r.Heap.Marking && i >= r.SnapshotBase.Bufs
		case PhaseSweep:
			return i >= strGc.Sweep[0] && i < strGc.Sweep[1]
		}
	}
	return false
}

func (r *Runtime) isObjDoomed(i int) bool {
	// Out-of-bounds, free, or unswept white objects are doomed.
	if i >= r.Heap.Len() {
		return true
	}
	if i >= len(r.Heap.marks.color) {
		return false
	}
	c := r.Heap.marks.color[i]
	if c == ColorFree {
		return true
	}
	if c != ColorWhite {
		return false
	}
	switch r.Gc.phase {
	case PhaseIdle:
		return false
	case PhaseMark:
		return !r.Heap.Marking && i >= r.SnapshotBase.Heap
	case PhaseSweep:
		return i >= r.Gc.objSweepAt && i < r.Gc.objSweepEnd
	}
	return false
}

// StepBounded runs one bounded incremental step if a cycle is active or due.
func (r *Runtime) StepBounded() {
	// Run one bounded step if a cycle is active or allocation reached trigger.
	if r.isBusy() {
		return
	}
	if r.Strings.Gc.Deref().Wanted {
		r.Poll()
	}
	if r.Gc.phase == PhaseIdle && !r.Gc.requested && r.Used() < r.Gc.trigger {
		return
	}
	r.runStep()
}

// CollectFull finishes any active cycle and runs one complete full collection
// with ShrinkFull aggressiveness.
func (r *Runtime) CollectFull() {
	if r.isBusy() {
		return
	}
	if r.Gc.phase != PhaseIdle {
		r.Gc.shrinkMode.Upgrade(ShrinkFull)
		r.finishCycle()
	}
	r.Gc.shrinkMode.Upgrade(ShrinkFull)
	r.finishCycle()
}

// StartForTest finishes any active cycle and starts a fresh cycle in PhaseMark.
func (r *Runtime) StartForTest() {
	if r.Gc.phase != PhaseIdle {
		r.finishCycle()
	}
	r.start()
}

// StepOneForTest runs one minimal-budget step and reports whether the cycle returned to PhaseIdle.
func (r *Runtime) StepOneForTest() bool {
	r.Gc.debt = 1
	r.step()
	return r.Gc.phase == PhaseIdle
}

// InSweepPast reports whether the collector is in PhaseSweep and has already passed object id.
func (r *Runtime) InSweepPast(id Id) bool {
	return r.Gc.phase == PhaseSweep && int(id) < r.Gc.objSweepAt
}

// Pending reports whether a collector step has been requested.
func (r *Runtime) Pending() bool {
	return r.Gc.requested
}

func (r *Runtime) finishCycle() {
	// Drive full-budget steps until the cycle completes and release suspend ownership.
	for {
		r.Gc.debt = MaxWork
		r.step()
		if r.Gc.phase == PhaseIdle {
			break
		}
	}
	r.Gc.requested = false
	if r.Gc.ownsSuspend {
		r.Gc.ownsSuspend = false
		r.SuspendWanted = false
	}
}

func (r *Runtime) step() {
	// Compute work budget from accumulated object and string allocation debt.
	var started time.Time
	if r.Stats != nil {
		started = time.Now()
	}
	strGc := r.Strings.Gc.Deref()
	debt := r.Gc.debt + strGc.Debt
	var budget int
	if Stress() {
		budget = max(debt*Mul, StressWork)
	} else {
		budget = min(max(debt*Mul, Step*Mul), MaxWork)
	}
	r.Gc.debt = max(debt-budget/Mul, 0)
	if mutStr := r.Strings.Gc.GetMut(); mutStr != nil {
		mutStr.Debt = 0
	}

	// Advance the collector by the phase it is in.
	switch r.Gc.phase {
	case PhaseIdle:
		r.start()
	case PhaseMark:
		if r.Heap.Marking {
			r.mark(budget)
		} else {
			r.sweepWeak(budget)
		}
	case PhaseSweep:
		r.sweep(budget)
	}

	// Request another step when debt remains and record the pause.
	if r.Gc.phase != PhaseIdle && (Stress() || r.Gc.debt >= Step) {
		r.request()
	}
	if r.Stats != nil {
		r.Stats.RecordPause(uint64(time.Since(started).Nanoseconds()))
	}
}

func (r *Runtime) start() {
	// Transition Idle -> Mark: initialize colors, shade base objects, and mark roots.
	r.Gc.debt = 0
	r.Gc.phase = PhaseMark
	r.Gc.ObjLimit = 0
	r.Gc.CellLimit = 0
	r.Gc.weak = nil

	// Size the color tables and start a string cycle.
	r.Heap.marks.color = resizeSlice(r.Heap.marks.color, r.Heap.Len(), ColorWhite)
	r.Gc.cellColor = resizeSlice(r.Gc.cellColor, len(r.Cells), ColorWhite)
	r.Strings.startCycle(r.SnapshotBase.Bufs)
	r.Heap.Marking = true

	// Shade the base objects grey and mark the roots.
	base := min(r.SnapshotBase.Heap, r.Heap.Len())
	for id := 0; id < base; id++ {
		r.Heap.marks.color[id] = ColorGrey
		r.Heap.marks.grey = append(r.Heap.marks.grey, Id(id))
	}
	r.withMarker(func(m *marker) { m.roots() })
}

func (r *Runtime) mark(budget int) {
	// Advance incremental marking; transition to SweepWeak or Sweep when complete.
	done := false
	r.withMarker(func(m *marker) {
		done = m.propagate(budget)
	})
	if !done {
		return
	}

	// End marking, then sweep at once without weak tables or else restart the weak
	// table scan from the first table.
	r.Heap.Marking = false
	if r.Gc.weak == nil {
		r.startSweep()
		return
	}
	r.Gc.weak.waiting = nil
	r.Gc.weak.parked = nil
	r.Gc.weak.atTable = 0
	r.Gc.weak.atPos = 0
}

func (r *Runtime) sweepWeak(budget int) {
	// Sweep dead keys out of live WeakMaps/WeakSets before freeing any objects.
	weak := r.Gc.weak
	if weak == nil {
		r.startSweep()
		return
	}
	r.Gc.weak = nil
	done := r.Heap.sweepWeak(weak, budget)
	r.Gc.weak = weak
	if done {
		r.startSweep()
	}
}

func (r *Runtime) startSweep() {
	// Freeze sweep bounds so allocations made during sweep survive without coloring.
	r.Gc.weak = nil
	r.Gc.live = r.Used()
	r.Gc.phase = PhaseSweep
	strGc := r.Strings.Gc.DerefMut()
	strGc.phase = PhaseSweep

	// Freeze the object and cell sweep bounds.
	r.Gc.objSweepAt = r.SnapshotBase.Heap
	r.Gc.objSweepEnd = r.Heap.Len()
	r.Gc.cellSweepAt = r.SnapshotBase.Cells
	r.Gc.cellSweepEnd = len(r.Gc.cellColor)

	// Set the string and atom sweep ranges.
	strGc.Sweep = [2]int{r.SnapshotBase.Bufs, len(strGc.Color)}
	strGc.AtomSweep = [2]int{r.SnapshotBase.Atoms, len(r.Strings.AtomStr)}
}

func (r *Runtime) withMarker(fn func(m *marker)) {
	// Temporarily move color tables into marker, run fn, and restore them.
	strGc := r.Strings.Gc.DerefMut()
	m := marker{
		rt:       r,
		marks:    r.Heap.marks,
		cells:    r.Gc.cellColor,
		strs:     strGc.Color,
		growLive: strGc.GrowLive,
		weak:     r.Gc.weak,
	}
	r.Heap.marks = marks{}
	r.Gc.cellColor = nil
	strGc.Color = nil
	strGc.GrowLive = nil
	r.Gc.weak = nil

	// Run the function against a marker built from the saved state.
	fn(&m)

	// Save the marker's state back into the collector.
	r.Gc.weak = m.weak
	r.Heap.marks = m.marks
	r.Gc.cellColor = m.cells
	strGc.Color = m.strs
	strGc.GrowLive = m.growLive
}

func (r *Runtime) sweep(budget int) {
	// Publish high-water stats before freeing slots in this sweep step.
	if r.Stats != nil {
		r.Stats.PublishFrom(
			r.Heap,
			r.Gc,
			len(r.Cells),
			len(r.Strings.Bufs),
			r.Strings.BufsFreeLen(),
			len(r.Strings.AtomStr),
			r.Strings.AtomFreeLen(),
		)
	}
	work := 0
	freeBefore := r.Gc.FreeLen() + r.CellFreeLen() + r.Strings.BufsFreeLen()

	// Sweep atoms first while their backing string texts are still present for map deletion.
	strGc := r.Strings.Gc.DerefMut()
	for strGc.AtomSweep[0] < strGc.AtomSweep[1] && work < budget {
		work += r.Strings.sweepAtom(strGc.AtomSweep[0])
		strGc.AtomSweep[0]++
	}

	// Sweep objects.
	for r.Gc.objSweepAt < r.Gc.objSweepEnd && work < budget {
		at := r.Gc.objSweepAt
		work++
		switch r.Heap.marks.color[at] {
		case ColorWhite:
			r.Heap.marks.color[at] = ColorFree
			if r.OnSweepObj != nil {
				r.OnSweepObj(Id(at), r.Heap.Get(at))
			}
			r.Heap.Put(at, NewObj(nil, KindOrdinary))
			r.Gc.free = append(r.Gc.free, Id(at))
			work += FreeWork
		case ColorBlack:
			r.Heap.marks.color[at] = ColorWhite
		}
		r.Gc.objSweepAt++
	}

	// Sweep closure cells.
	for r.Gc.cellSweepAt < r.Gc.cellSweepEnd && work < budget {
		at := r.Gc.cellSweepAt
		work++
		switch r.Gc.cellColor[at] {
		case ColorWhite:
			r.Gc.cellColor[at] = ColorFree
			r.Cells[at] = UndefValue()
			r.Gc.cellFree = append(r.Gc.cellFree, uint32(at))
		case ColorBlack:
			r.Gc.cellColor[at] = ColorWhite
		}
		r.Gc.cellSweepAt++
	}

	// Sweep strings.
	for strGc.Sweep[0] < strGc.Sweep[1] && work < budget {
		work += r.Strings.sweepStr(strGc.Sweep[0])
		strGc.Sweep[0]++
	}

	// Subtract the freed slots from the live count and stop when the budget is
	// spent.
	freed := r.Gc.FreeLen() + r.CellFreeLen() + r.Strings.BufsFreeLen() - freeBefore
	r.Gc.live = max(r.Gc.live-freed, 0)
	if work >= budget {
		return
	}

	// Run post-sweep heap tail trim and auxiliary arena trim if sparse.
	if r.Gc.trim == nil && strGc.auxTrim == nil && r.sparse() {
		r.startTrim(false)
	}
	skipAux := false
	if r.Gc.trim != nil {
		skipAux = r.Gc.trim.postAux
		if !r.trim(&work, budget) {
			return
		}
	}
	if !skipAux {
		hadAux := strGc.auxTrim != nil
		if !r.auxTrim(&work, budget) {
			return
		}
		if hadAux && r.sparse() {
			r.startTrim(true)
			if !r.trim(&work, budget) {
				return
			}
		}
	}

	// Finish cycle: return to PhaseIdle and compute the next trigger threshold.
	strGc.phase = PhaseIdle
	r.Gc.phase = PhaseIdle
	r.Gc.shrinkMode = ShrinkCompute
	if Stress() {
		r.Gc.trigger = 0
	} else {
		r.Gc.trigger = r.Gc.live + max(r.Gc.live, Floor)
	}
	r.Poll()
}
