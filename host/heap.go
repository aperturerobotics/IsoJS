package host

import (
	"fmt"
	"math"
)

// The heap size model: what each part of the reachable heap counts, in bytes.
// The model is independent of the platform, so a measurement is the same
// everywhere, and garbage never counts.
//
//   - An object the run made: ObjectBytes, plus PropertyBytes per own
//     property, ElementBytes per array element, EntryBytes per Map or Set entry,
//     and EntryBytes per WeakMap or WeakSet entry whose key is reachable. A
//     function's name and length are part of it, and the program body's
//     function object counts nothing.
//   - An ArrayBuffer's storage: one per byte, once however many views share it.
//   - What the fresh runtime made (built-ins and the lazy groups it sets up
//     later) counts nothing, though what the program stored on it does.
//   - A string or dynamically interned property key: StringBytes plus two per
//     UTF-16 code unit, once per live string. An error's stack text counts as
//     part of the error, and the runtime's own strings count nothing.
//   - A console line the run keeps: its UTF-8 bytes plus one.
//   - A BigInt wider than 128 bits: BigIntBytes plus one per magnitude byte,
//     once per distinct value. Smaller BigInts count nothing.
//
// Measuring walks the reachable heap, so it is paced by allocation: the run
// counts roughly what it allocated since the last measurement, and measures
// again at its next safe point once that could have taken it past the limit,
// as its body returns and when the run ends.
const (
	// ObjectBytes is the cost charged for an object.
	ObjectBytes uint64 = 64
	// PropertyBytes is the cost charged for an own property.
	PropertyBytes uint64 = 32
	// ElementBytes is the cost charged for an array element.
	ElementBytes uint64 = 16
	// EntryBytes is the cost charged for a Map or Set entry.
	EntryBytes uint64 = 32
	// StringBytes is the cost charged for a string, before its code units.
	StringBytes uint64 = 16
	// BigIntBytes is the cost charged for a wide BigInt, before its magnitude.
	BigIntBytes uint64 = 16
	// FuelBytes is what a unit of fuel is assumed to allocate, for growth
	// nothing else counts.
	FuelBytes uint64 = 2

	// heapHysteresisDivisor sets the least debt that makes a measurement due:
	// a sixteenth of the limit, or of the last measurement at a wait.
	heapHysteresisDivisor uint64 = 16
	// bigIntInlineMaxBits is the widest BigInt that counts nothing.
	bigIntInlineMaxBits = 128
	bitsPerByte         = 8
	bitsPerWord         = 64
	wordShift           = 6
	wordMask            = bitsPerWord - 1
	// maxStorageBytes is the largest storage buffer StorageZeroed allocates.
	maxStorageBytes = math.MaxInt32
)

// HeapMeter paces one run's heap measurements against its limit, or at its
// waits for the host when it has none.
type HeapMeter struct {
	// Limit is the heap limit, or nil for none.
	Limit *uint64
	// Waits measures at the run's waits for the host too.
	Waits bool
	// Debt is roughly what the run allocated since the last measurement.
	Debt uint64
	// Live is the last measurement, or nil before the first of a restored run.
	Live *uint64
	// Objects and Strings are the arena lengths as of the last look, whose
	// growth is charged.
	Objects int
	// Strings is the string arena length as of the last measurement.
	Strings int
}

// Due reports whether a measurement is due at a safe point: once the debt
// could have taken the run past its limit, but not before it reaches a
// sixteenth of the limit.
func (m *HeapMeter) Due() bool {
	if m.Limit == nil {
		return false
	}
	if m.Live == nil {
		return true
	}
	limit := *m.Limit
	return m.Debt >= max(saturatingSub(limit, *m.Live), limit/heapHysteresisDivisor)
}

// DueAtWait reports whether a measurement is due at a wait for the host: once
// the run allocated a sixteenth of what it last reached.
func (m *HeapMeter) DueAtWait() bool {
	if m.Live == nil {
		return true
	}
	return m.Debt > 0 && m.Debt >= *m.Live/heapHysteresisDivisor
}

// OnHeapTruncate charges object growth up to oldLen not charged yet and resets
// the high-water mark after the collector frees slots at the heap's end.
func (m *HeapMeter) OnHeapTruncate(oldLen, newLen int) {
	m.Debt += uint64(max(oldLen-m.Objects, 0)) * ObjectBytes
	m.Objects = newLen
}

// OnStringsTruncate charges string growth up to oldLen not charged yet and
// resets the high-water mark after the collector frees slots at the string
// table's end.
func (m *HeapMeter) OnStringsTruncate(oldLen, newLen int) {
	m.Debt += uint64(max(oldLen-m.Strings, 0)) * StringBytes
	m.Strings = newLen
}

// overEstimate reports whether the last measurement plus the debt and extra
// could pass the limit, or nothing was measured yet.
func (m *HeapMeter) overEstimate(extra uint64) bool {
	return m.Live == nil || saturatingAdd(saturatingAdd(*m.Live, m.Debt), extra) > *m.Limit
}

// SavedHeapMeterKind tells what EnterHeapLimit changed.
type SavedHeapMeterKind uint8

// Saved heap meter kinds.
const (
	// SavedHeapMeterUnchanged means the limit did not change, so there is nothing to restore.
	SavedHeapMeterUnchanged SavedHeapMeterKind = iota
	// SavedHeapMeterWasNone means there was no meter, so drop the temporary one.
	SavedHeapMeterWasNone
	// SavedHeapMeterPaused means the meter was removed for the scope, so put it back.
	SavedHeapMeterPaused
	// SavedHeapMeterLimit means only the meter's limit changed, so restore it.
	SavedHeapMeterLimit
)

// saturatingAdd returns a + b, or math.MaxUint64 on overflow.
func saturatingAdd(a, b uint64) uint64 {
	if a > math.MaxUint64-b {
		return math.MaxUint64
	}
	return a + b
}

// saturatingSub returns a - b, or 0 when b > a.
func saturatingSub(a, b uint64) uint64 {
	if b > a {
		return 0
	}
	return a - b
}

// sameLimit reports whether two optional limits are equal.
func sameLimit(a, b *uint64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// copyLimit returns an independent copy of an optional limit.
func copyLimit(l *uint64) *uint64 {
	if l == nil {
		return nil
	}
	v := *l
	return &v
}

// heapLimit returns the run's configured heap limit, or nil for none.
func (vm *VM) heapLimit() *uint64 {
	if vm.Limits.MaxHeapBytes == 0 {
		return nil
	}
	return copyLimit(&vm.Limits.MaxHeapBytes)
}

// newHeapMeter returns a meter whose high-water marks are the arenas' lengths.
func (vm *VM) newHeapMeter(limit *uint64, waits bool, live *uint64) *HeapMeter {
	return &HeapMeter{
		Limit:   limit,
		Waits:   waits,
		Live:    live,
		Objects: len(vm.Heap),
		Strings: vm.Atoms.Len(),
	}
}

// StartHeapMeter starts pacing measurements once the run is set up, if it has
// a heap limit or measures at its waits. A restored run measures at its first
// safe point under a limit, else at its first wait.
func (vm *VM) StartHeapMeter(restored, waits bool) {
	// Turn metering off when there is no limit and the run does not measure at waits.
	limit := vm.heapLimit()
	if limit == nil && !waits {
		vm.HeapMeter = nil
		return
	}
	var live *uint64
	if !restored {
		live = new(uint64)
	}
	vm.HeapMeter = vm.newHeapMeter(limit, waits, live)
}

// EnterHeapLimit applies a scoped heap limit override, returning the state to
// pass to RestoreHeapLimit when the scope ends.
func (vm *VM) EnterHeapLimit(newLimit *uint64) SavedHeapMeter {
	// Remember the current limit and do nothing when the scope does not change it.
	var prevLimit *uint64
	if vm.HeapMeter != nil {
		prevLimit = copyLimit(vm.HeapMeter.Limit)
	}
	if sameLimit(prevLimit, newLimit) {
		return SavedHeapMeter{Kind: SavedHeapMeterUnchanged}
	}

	// Without a meter, attach a temporary one that measures at its first check.
	if vm.HeapMeter == nil {
		vm.HeapMeter = vm.newHeapMeter(copyLimit(newLimit), false, nil)
		return SavedHeapMeter{Kind: SavedHeapMeterWasNone}
	}

	// Lifting the limit of a meter that does not measure at waits pauses it.
	if newLimit == nil && !vm.HeapMeter.Waits {
		meter := vm.HeapMeter
		vm.HeapMeter = nil
		return SavedHeapMeter{Kind: SavedHeapMeterPaused, Meter: meter}
	}

	// Charge growth against the old limit, then install the new one.
	vm.heapCharge(0)
	vm.setMeterLimit(newLimit)
	return SavedHeapMeter{Kind: SavedHeapMeterLimit, Limit: prevLimit}
}

// setMeterLimit changes the meter's limit; one tightened below the current
// estimate forces a measurement rather than waiting for the debt to build up.
func (vm *VM) setMeterLimit(limit *uint64) {
	m := vm.HeapMeter
	if m == nil {
		return
	}
	m.Limit = copyLimit(limit)
	if limit != nil && m.Live != nil && saturatingAdd(*m.Live, m.Debt) > *limit {
		m.Live = nil
		m.Debt = 0
	}
}

// RestoreHeapLimit restores the heap meter state EnterHeapLimit saved.
func (vm *VM) RestoreHeapLimit(saved SavedHeapMeter) {
	switch saved.Kind {
	case SavedHeapMeterWasNone:
		vm.HeapMeter = nil
	case SavedHeapMeterPaused:
		// Growth while paused went uncounted, so the next check measures.
		m := saved.Meter
		m.Live = nil
		m.Debt = 0
		m.Objects = len(vm.Heap)
		m.Strings = vm.Atoms.Len()
		vm.HeapMeter = m
	case SavedHeapMeterLimit:
		vm.heapCharge(0)
		vm.setMeterLimit(saved.Limit)
	}
}

// MakingBuiltins runs setup, a lazy group of built-ins, noting the objects,
// strings and atoms it makes as the runtime's own, which measurement skips.
func (vm *VM) MakingBuiltins(setup func(*VM)) {
	// Run the setup and note everything it appended as the runtime's own.
	heapLen, strLen, atomLen := len(vm.Heap), vm.Atoms.Len(), vm.Atoms.AtomCount()
	setup(vm)

	// Mark everything appended while setup ran.
	for id := heapLen; id < len(vm.Heap); id++ {
		vm.LazyBuiltins = append(vm.LazyBuiltins, ID(id))
	}
	for id := strLen; id < vm.Atoms.Len(); id++ {
		vm.Atoms.SetBuiltin(StrID(id))
	}
	for i := atomLen; i < vm.Atoms.AtomCount(); i++ {
		vm.Atoms.SetAtomBuiltin(SymLast + 1 + Atom(i))
	}
}

// ChargeHeap charges the meter with bytes an instruction or built-in adds to an
// existing object, which no arena growth would count.
func (vm *VM) ChargeHeap(bytes uint64) {
	if vm.HeapMeter != nil {
		vm.HeapMeter.Debt = saturatingAdd(vm.HeapMeter.Debt, bytes)
	}
}

// ChargeElements charges the meter with n elements added to an existing array.
func (vm *VM) ChargeElements(n int) { vm.ChargeHeap(uint64(max(n, 0)) * ElementBytes) }

// ChargeProps charges the meter with the own properties id gained since it had before.
func (vm *VM) ChargeProps(id ID, before int) {
	if o := vm.GetObj(id); o != nil {
		vm.ChargeHeap(uint64(max(len(o.Props)-before, 0)) * PropertyBytes)
	}
}

// logLineBytes is what one console line counts once it crosses to the host:
// its UTF-8 bytes plus one for the line itself.
func logLineBytes(line string) uint64 { return uint64(len(line)) + 1 }

// PushLogLine adds a console line. Once MaxOutputBytes worth of lines is kept,
// later lines are only counted as dropped; kept lines are charged to the meter.
func (vm *VM) PushLogLine(line string) {
	// Drop the line once the output limit is reached; the dropped count is reported instead.
	bytes := logLineBytes(line)
	if limit := vm.Limits.MaxOutputBytes; limit > 0 && (vm.LogDropped > 0 || saturatingAdd(vm.LogBytes, bytes) > limit) {
		vm.LogDropped++
		return
	}
	vm.LogBytes += bytes
	vm.ChargeHeap(bytes)
	vm.Logs = append(vm.Logs, line)
}

// TakeLogs returns the console lines kept and how many were dropped, resetting both.
func (vm *VM) TakeLogs() ([]string, int) {
	logs, dropped := vm.Logs, vm.LogDropped
	vm.Logs, vm.LogDropped, vm.LogBytes = nil, 0, 0
	return logs, dropped
}

// RecountLogs recounts the size of restored logs, so a resumed run continues
// within the output limit it had.
func (vm *VM) RecountLogs() {
	vm.LogBytes = 0
	for _, line := range vm.Logs {
		vm.LogBytes += logLineBytes(line)
	}
	vm.LogDropped = 0
}

// HeapAdmit admits bytes of storage about to be allocated: under a heap limit,
// what cannot fit is refused before it is allocated, and the limit's error
// ends the run instead.
func (vm *VM) HeapAdmit(bytes int) bool {
	// Admit everything when no limit applies, and nothing once the run has failed.
	m := vm.HeapMeter
	if m == nil || m.Limit == nil {
		return true
	}
	if vm.Fatal != nil {
		return false
	}
	size := uint64(max(bytes, 0))
	if !m.overEstimate(size) {
		return true
	}

	// The rough count includes garbage: measure what is reachable first.
	limit := *m.Limit
	vm.heapMeasure()
	if vm.Fatal != nil {
		return false
	}
	var live uint64
	if vm.HeapMeter != nil && vm.HeapMeter.Live != nil {
		live = *vm.HeapMeter.Live
	}
	if saturatingAdd(live, size) <= limit {
		return true
	}
	vm.heapOver(limit)
	return false
}

// heapOver ends the run with the memory limit's error.
func (vm *VM) heapOver(limit uint64) {
	vm.Fatal = &Diagnostic{
		Kind:    DiagHeapLimit,
		Message: fmt.Sprintf("Execution exceeded its memory limit of %d bytes.", limit),
	}
	vm.StopRequested = true
}

// heapCharge charges what the arenas grew by, and fuel units of fuel.
func (vm *VM) heapCharge(fuel uint64) {
	// Without a meter there is nothing to charge.
	m := vm.HeapMeter
	if m == nil {
		return
	}
	objects, strs := len(vm.Heap), vm.Atoms.Len()
	grown := uint64(max(objects-m.Objects, 0))*ObjectBytes + uint64(max(strs-m.Strings, 0))*StringBytes
	m.Debt = saturatingAdd(m.Debt, saturatingAdd(grown, fuel*FuelBytes))
	m.Objects, m.Strings = objects, strs
}

// HeapPoint is a safe point after fuel units of fuel: it measures the heap
// when that is due.
func (vm *VM) HeapPoint(fuel uint64) {
	vm.heapCharge(fuel)
	if vm.HeapMeter != nil && vm.HeapMeter.Due() {
		vm.heapMeasure()
	}
}

// HeapBodyEnd measures the heap once more as the body returns v, with the
// body's bindings and v still reachable.
func (vm *VM) HeapBodyEnd(v Value) {
	// Skip the final measurement when the run failed or has no limit.
	if vm.Fatal != nil || !vm.heapLimited() {
		return
	}
	vm.heapCharge(0)
	vm.Stack = append(vm.Stack, v)
	vm.heapMeasure()
	vm.Stack = vm.Stack[:len(vm.Stack)-1]
}

// HeapWait runs as the run stops to wait for the host: a meter that measures
// at waits measures once the run allocated enough since its last measurement.
func (vm *VM) HeapWait() {
	if vm.Fatal != nil || vm.Finished || vm.Replaying || vm.HeapMeter == nil || !vm.HeapMeter.Waits {
		return
	}
	vm.heapCharge(0)
	if vm.HeapMeter.DueAtWait() {
		vm.heapMeasure()
	}
}

// HeapFinal measures what the ended run leaves reachable against its limit.
func (vm *VM) HeapFinal() {
	if vm.Fatal == nil && vm.heapLimited() {
		vm.heapMeasure()
	}
}

// HeapEnterEnd runs at the end of a host entry into the VM: it charges arena
// growth and measures whenever the limit could have been passed, else
// measures as at a wait.
func (vm *VM) HeapEnterEnd() {
	// Skip the end of entry accounting when the run failed or has no meter.
	if vm.Fatal != nil || vm.HeapMeter == nil {
		return
	}
	vm.heapCharge(0)
	m := vm.HeapMeter
	if m.Due() || (m.Limit != nil && m.overEstimate(0)) {
		vm.heapMeasure()
		return
	}
	vm.HeapWait()
}

// heapLimited reports whether the run has a metered heap limit.
func (vm *VM) heapLimited() bool { return vm.HeapMeter != nil && vm.HeapMeter.Limit != nil }

// heapMeasure measures the heap; over the limit, the run stops at its next check.
func (vm *VM) heapMeasure() {
	// Measure the reachable heap and record it, unless metering is off.
	bytes := Measure(vm)
	vm.HeapBytes = bytes
	m := vm.HeapMeter
	if m == nil {
		return
	}

	// Record the measurement as the last live size and reset the debt.
	live := bytes
	m.Live = &live
	m.Debt = 0

	// Treat a run over its limit as failed.
	if m.Limit == nil || bytes <= *m.Limit || vm.Fatal != nil {
		return
	}
	vm.heapOver(*m.Limit)
}

// StorageZeroed returns a zeroed storage buffer of n bytes once the heap limit
// admits it. A refused or impossible allocation sets vm.Fatal and returns it.
func StorageZeroed(vm *VM, n int) ([]byte, error) {
	if !vm.HeapAdmit(n) {
		if vm.Fatal == nil {
			vm.Fatal = &Diagnostic{Kind: DiagHeapLimit, Message: "storage refused by the heap limit"}
		}
		return nil, vm.Fatal
	}
	if n < 0 || n > maxStorageBytes {
		vm.Fatal = &Diagnostic{Kind: DiagInternal, Message: fmt.Sprintf("cannot allocate %d bytes of storage", n)}
		vm.StopRequested = true
		return nil, vm.Fatal
	}
	return make([]byte, n), nil
}

// BigIntByteSize returns what a BigInt counts: BigIntBytes plus its magnitude
// in bytes once wider than 128 bits, else 0.
func BigIntByteSize(n *BigNum) uint64 {
	if n == nil || n.Int == nil {
		return 0
	}
	bits := uint64(n.Int.BitLen())
	if bits <= bigIntInlineMaxBits {
		return 0
	}
	return BigIntBytes + (bits+bitsPerByte-1)/bitsPerByte
}

// lazyBuiltinBitSet marks the lazy built-ins at or above base, sized only
// through the highest one in the heap.
func lazyBuiltinBitSet(vm *VM, base int) BitSet {
	// Without lazy built-ins the set is empty.
	if len(vm.LazyBuiltins) == 0 {
		return NewBitSet(0)
	}

	// Size the set through the highest in-range lazy built-in.
	above := max(len(vm.Heap)-base, 0)
	ownLen := 0
	for _, id := range vm.LazyBuiltins {
		if i := int64(id) - int64(base); i >= 0 && i < int64(above) {
			ownLen = max(ownLen, int(i)+1)
		}
	}
	own := NewBitSet(ownLen)
	for _, id := range vm.LazyBuiltins {
		if i := int64(id) - int64(base); i >= 0 && i < int64(ownLen) {
			own.Insert(int(i))
		}
	}
	return own
}

// heapWalk is the state of one measurement.
type heapWalk struct {
	vm      *VM
	objects BitSet
	cells   BitSet
	strings BitSet
	atoms   BitSet
	bigs    BitSet
	// buffers dedups storage shared by several ArrayBuffer objects.
	buffers map[*ArrayBuffer]bool
	work    []ID
	weak    []ID
	bytes   uint64
	// skipBuiltinStrings drops the runtime's own strings while a built-in's
	// children are seen.
	skipBuiltinStrings bool
}

// object marks id reachable, queueing it the first time.
func (w *heapWalk) object(id ID) {
	if w.objects.Insert(int(id)) {
		w.work = append(w.work, id)
	}
}

// cell marks cell c reachable and sees its value the first time.
func (w *heapWalk) cell(c uint32) {
	if w.cells.Insert(int(c)) {
		w.value(w.vm.Cells[c])
	}
}

// atom counts a key interned after the fresh runtime, once.
func (w *heapWalk) atom(a Atom) {
	if a <= SymLast {
		return
	}
	i := int(a - SymLast - 1)
	if i < w.vm.BaseAtoms || !w.atoms.Insert(i) || w.vm.Atoms.IsAtomBuiltin(a) {
		return
	}
	w.bytes += StringBytes + 2*UTF16Len(w.vm.Atoms.AtomStr(a))
}

// value sees what v references.
func (w *heapWalk) value(v Value) {
	switch v.Kind {
	case ValObj:
		w.object(ID(v.Ref))
	case ValStr:
		w.string(StrID(v.Ref))
	case ValBig:
		if w.bigs.Insert(int(v.Ref)) {
			w.bytes += BigIntByteSize(&w.vm.BigInts[v.Ref])
		}
	}
}

// string counts a string buffer once.
func (w *heapWalk) string(s StrID) {
	if w.skipBuiltinStrings && (int(s) < w.vm.BaseStrings || w.vm.Atoms.IsBuiltin(s)) {
		return
	}
	if w.strings.Insert(int(s)) {
		w.bytes += StringBytes + 2*w.vm.Atoms.UTF16Len(s)
	}
}

// frames sees what call frames reference.
func (w *heapWalk) frames(frames []Frame) {
	for _, f := range frames {
		if f.Callee != NoID {
			w.object(f.Callee)
		}
		w.value(f.This)
	}
}

// coroutine sees what a coroutine references.
func (w *heapWalk) coroutine(c *Coroutine) {
	if c.Promise != NoID {
		w.object(c.Promise)
	}
	if c.Saved != nil {
		w.frames(c.Saved.Frames)
		for _, v := range c.Saved.Stack {
			w.value(v)
		}
	}
}

// roots sees everything the VM reaches directly.
func (w *heapWalk) roots() {
	// Mark the realm intrinsics.
	vm := w.vm
	r := vm.Realm
	for _, id := range []ID{r.Global, r.ObjectProto, r.FunctionProto, r.ArrayProto, r.PromiseProto, r.ErrorProto} {
		w.object(id)
	}
	for _, id := range r.ErrorProtos {
		w.object(id)
	}

	// Mark the globals, the stack and the frames.
	for key, v := range vm.Globals {
		w.atom(key)
		w.value(v)
	}
	for _, v := range vm.Stack {
		w.value(v)
	}
	w.frames(vm.Frames)

	// Mark the live coroutines and the values pinned by the host.
	for i := range vm.Coroutines {
		if !vm.Coroutines[i].Done {
			w.coroutine(&vm.Coroutines[i])
		}
	}
	for _, v := range vm.Pinned {
		w.value(v)
	}

	// Mark the queued jobs and the last thrown value.
	for _, j := range vm.Jobs {
		w.value(j.Value)
		w.value(j.Reaction.OnFulfilled)
		w.value(j.Reaction.OnRejected)
		if j.Reaction.Derived != NoID {
			w.object(j.Reaction.Derived)
		}
	}
	if vm.LastThrown != nil {
		w.value(vm.LastThrown.Value)
	}
}

// head sees what an object references besides its own properties.
func (w *heapWalk) head(o *Obj) {
	// See the prototype, the array elements and the closure's captured state.
	if o.Proto != NoID {
		w.object(o.Proto)
	}
	for _, v := range o.Elems {
		w.value(v)
	}
	if c := o.Closure; c != nil {
		for _, cell := range c.Upvals {
			w.cell(cell)
		}
		w.value(c.This)
		w.value(c.Home)
		w.value(c.Fields)
	}
	if n := o.Native; n != nil {
		for _, v := range n.Data {
			w.value(v)
		}
	}
	if b := o.Bound; b != nil {
		w.object(b.Target)
		w.value(b.This)
		for _, v := range b.Args {
			w.value(v)
		}
	}
	if p := o.Promise; p != nil {
		w.value(p.Result)
		for _, r := range p.Reactions {
			w.value(r.OnFulfilled)
			w.value(r.OnRejected)
			if r.Derived != NoID {
				w.object(r.Derived)
			}
		}
	}

	// Weak collections' entries are walked as ephemerons instead.
	if o.Kind != KindWeakMap && o.Kind != KindWeakSet {
		for _, e := range o.Entries {
			w.value(e.Key)
			w.value(e.Value)
		}
	}
	if o.View != nil {
		w.object(o.View.Buffer)
	}
	if p := o.Proxy; p != nil {
		w.object(p.Target)
		w.object(p.Handler)
	}
	if ns := o.Namespace; ns != nil {
		for _, a := range ns.Exports {
			w.atom(a)
		}
	}
	if o.Kind == KindGenerator && int(o.Coroutine) < len(w.vm.Coroutines) {
		w.coroutine(&w.vm.Coroutines[o.Coroutine])
	}
	w.value(o.Prim)
}

// prop sees one own property's key and value.
func (w *heapWalk) prop(p *PropEntry) {
	w.atom(p.Key)
	w.value(p.Value)
	if p.Accessor != nil {
		w.value(p.Accessor.Get)
		w.value(p.Accessor.Set)
	}
}

// isFunctionKind reports whether objects of kind carry a name and length that
// count as part of them.
func isFunctionKind(k ObjKind) bool {
	return k == KindFunction || k == KindNative || k == KindBound
}

// objectBytes returns what an object the run made counts itself.
func (vm *VM) objectBytes(o *Obj) uint64 {
	// The program's body has no function object of its own.
	if o.Kind == KindFunction && o.Closure != nil && len(vm.Protos) > 0 && o.Closure.Proto == vm.Protos[0] {
		return 0
	}
	props := len(o.Props)
	if isFunctionKind(o.Kind) {
		props = 0
		for i := range o.Props {
			if k := o.Props[i].Key; k != vm.Names.Name && k != vm.Names.Length {
				props++
			}
		}
	}
	own := ObjectBytes + PropertyBytes*uint64(props)
	switch o.Kind {
	case KindArray:
		return own + ElementBytes*uint64(len(o.Elems))
	case KindMap, KindSet:
		return own + EntryBytes*uint64(len(o.Entries))
	default:
		return own
	}
}

// Measure returns what the run can still reach, in the heap size model.
func Measure(vm *VM) uint64 {
	// Create the walk state sized to each arena, then mark the roots.
	var workBuf [64]ID
	w := heapWalk{
		vm:      vm,
		objects: NewBitSet(len(vm.Heap)),
		cells:   NewBitSet(len(vm.Cells)),
		strings: NewBitSet(vm.Atoms.Len()),
		atoms:   NewBitSet(vm.Atoms.AtomCount()),
		bigs:    NewBitSet(len(vm.BigInts)),
		work:    workBuf[:0],
	}
	w.roots()
	base := vm.BaseHeapLen
	own := lazyBuiltinBitSet(vm, base)

	// Ephemeron fixpoint: each reachable WeakMap is scanned once, parking the
	// values whose keys are not reached yet until their key is.
	scannedWeak := 0
	var waiting map[ID][]Value
	for {
		for len(w.work) > 0 {
			id := w.work[len(w.work)-1]
			w.work = w.work[:len(w.work)-1]
			if len(waiting) > 0 {
				if vals, ok := waiting[id]; ok {
					delete(waiting, id)
					for _, v := range vals {
						w.value(v)
					}
				}
			}
			w.visit(id, base, &own)
		}
		if scannedWeak >= len(w.weak) {
			break
		}
		for ; scannedWeak < len(w.weak); scannedWeak++ {
			o := &vm.Heap[w.weak[scannedWeak]]
			if o.Kind != KindWeakMap {
				continue
			}
			for _, e := range o.Entries {
				kid, isObj := e.Key.AsObj()
				switch {
				case !isObj:
					w.value(e.Key)
					w.value(e.Value)
				case w.objects.Get(int(kid)):
					w.value(e.Value)
				default:
					if waiting == nil {
						waiting = make(map[ID][]Value)
					}
					waiting[kid] = append(waiting[kid], e.Value)
				}
			}
		}
		if len(w.work) == 0 {
			break
		}
	}

	// A weak entry counts while its key is reachable.
	for _, id := range w.weak {
		for _, e := range vm.Heap[id].Entries {
			if kid, isObj := e.Key.AsObj(); !isObj || w.objects.Get(int(kid)) {
				w.bytes += EntryBytes
			}
		}
	}

	// Kept console lines live outside the heap and count as they are logged.
	return w.bytes + vm.LogBytes
}

// visit counts one reachable object and sees what it references.
func (w *heapWalk) visit(id ID, base int, own *BitSet) {
	// Fetch the object and treat built-ins specially so that only what the program stored on them is counted.
	vm := w.vm
	o := &vm.Heap[id]

	// A built-in counts nothing itself, but what the program stored on it does.
	if int(id) < base || own.Get(int(id)-base) {
		w.skipBuiltinStrings = true
		w.head(o)
		for i := range o.Props {
			w.prop(&o.Props[i])
		}
		w.skipBuiltinStrings = false
		return
	}
	if o.Kind == KindWeakMap || o.Kind == KindWeakSet {
		w.weak = append(w.weak, id)
	}
	w.bytes += vm.objectBytes(o)

	// Storage counts once, whole, however many buffers and views share it.
	if b := o.Buffer; b != nil && !w.buffers[b] {
		if w.buffers == nil {
			w.buffers = make(map[*ArrayBuffer]bool)
		}
		w.buffers[b] = true
		w.bytes += uint64(len(b.Data))
	}

	// An error's stack text is part of the error, a function's name and length part of it.
	w.head(o)
	for i := range o.Props {
		key := o.Props[i].Key
		if o.Kind == KindError && key == vm.Names.Stack {
			continue
		}
		if isFunctionKind(o.Kind) && (key == vm.Names.Name || key == vm.Names.Length) {
			continue
		}
		w.prop(&o.Props[i])
	}
}
