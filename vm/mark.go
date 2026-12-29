package vm

import (
	"fmt"
	"math/big"
)

// RefTracer is implemented by an object payload that a package outside vm
// stores with SetData or NewHost. TraceRefs passes every Value the payload
// holds to visit, wrapping a bare Id with ObjValue; a payload with none
// implements it as an empty method, so that a payload nobody has classified
// stops the collector instead of letting it free what the payload holds.
type RefTracer interface {
	// TraceRefs calls visit once for each Value the payload holds.
	TraceRefs(visit func(Value))
}

// liveSet is the result of one mark: a bit per object slot, string slot and
// closure cell that a root reaches, and the heap meter's measure of what it
// reached.
type liveSet struct {
	objs  []uint64
	strs  []uint64
	cells []uint64
	// weak lists the weak collections' tables the mark reached, whose entries
	// for unreached keys pruneWeak drops before the sweep.
	weak []*OrderedMap
	// refs lists the reached WeakRefs whose target was unmarked when the
	// mark reached them; pruneWeak clears those it never marked.
	refs []*WeakRefData
	// registries lists the reached FinalizationRegistries, whose dead
	// targets pruneWeak takes out before the sweep.
	registries []*FinalizationData
	// bytes sums the reached slots under the size model the heap meter
	// charges by, psychoscript's (heap.rs 5): objBytes per object,
	// entryBytes per Map or Set entry, one per storage byte, eight per
	// BigInt word, and stringBytes per string slot plus two per byte of
	// flat text. A rope's halves are counted as strings of their own; the
	// built-ins (below the base marks) and source text count nothing.
	bytes uint64
}

// hasObj reports whether the mark reached object id.
func (s *liveSet) hasObj(id Id) bool {
	return s.objs[id>>6]&(1<<(id&63)) != 0
}

// hasStr reports whether the mark reached string id.
func (s *liveSet) hasStr(id StrID) bool {
	return s.strs[id>>6]&(1<<(id&63)) != 0
}

// marker walks the heap from the VM's roots. Its work lists hold slots that
// are marked but not yet scanned, so each slot is scanned once.
type marker struct {
	v    *Vm
	live liveSet
	objs []Id
	strs []StrID
	// waiting holds, per unmarked key of a reached WeakMap, the place in
	// waits, counted from one, of the newest value stored under it. The values
	// are marked when the key is scanned, or never.
	waiting map[Id]int
	waits   []waitingValue
	// quiet is how str counts what it marks: quietNone counts everything
	// the program made, quietSource leaves out text from its source, and
	// quietAll counts nothing.
	quiet quietMode
	// indexingWeak is true once an ephemeron chain deeper than two hops falls
	// back to registering unmarked weak keys in waiting.
	indexingWeak bool
	// unknown names the first payload type with no tracer, which makes the
	// mark incomplete.
	unknown string
}

// waitingValue is a WeakMap value whose key is unmarked, and the place of
// the next one under the same key, or zero.
type waitingValue struct {
	val  Value
	next int
}

// quietMode is how much of what it marks the marker's str counts.
type quietMode uint8

const (
	// quietNone counts every string the program made.
	quietNone quietMode = iota
	// quietSource leaves out text from the program's source.
	quietSource
	// quietAll counts nothing.
	quietAll
)

// markLive marks every object, string and cell slot the roots reach, or
// returns an error naming a payload type it cannot trace. It reads each reached
// slot once and writes one bit per reached slot, after clearing one bit
// per slot of each arena. It takes its bit sets and work lists from the
// last mark's scratch and allocates only when the heap outgrew them.
func (v *Vm) markLive() (liveSet, error) {
	// Size the bit sets to the arenas from the last mark's scratch.
	sc := &v.gc.scratch
	m := marker{v: v, objs: sc.objs[:0], strs: sc.strs[:0], waiting: sc.waiting, waits: sc.waits[:0], live: liveSet{
		objs:  zeroBits(sc.objBits, (v.Heap.Len()+63)/64),
		strs:  zeroBits(sc.strBits, (v.Atoms.bufs.Len()+63)/64),
		cells: zeroBits(sc.cellBits, (len(v.Cells)+63)/64),
		refs:  sc.refs[:0],
	}}
	sc.objBits, sc.strBits, sc.cellBits, sc.refs = nil, nil, nil, nil

	// Mark from the roots, resolve weak tables to a fixpoint, then mark from
	// the source roots, which count only what no other root reached first.
	m.roots()
	m.drain()
	m.drainWeak()
	m.quiet = quietSource
	m.sourceRoots()
	m.drain()
	m.drainWeak()
	m.countWeak()

	// Hand the work lists back, and fail a mark that met an untraced
	// payload.
	sc.objs, sc.strs = m.objs[:0], m.strs[:0]
	sc.waiting, sc.waits = nil, nil
	if len(m.waits) <= waitsKept {
		clear(m.waiting)
		sc.waiting, sc.waits = m.waiting, m.waits
	}
	if m.unknown != "" {
		return liveSet{}, fmt.Errorf("vm: payload %s has no tracer", m.unknown)
	}
	return m.live, nil
}

// liveScratch is the storage one mark leaves for the next: the bit sets,
// which the collection that used them hands back, and the work lists,
// empty.
type liveScratch struct {
	objBits, strBits, cellBits []uint64
	refs                       []*WeakRefData
	objs                       []Id
	strs                       []StrID
	waiting                    map[Id]int
	waits                      []waitingValue
}

// waitsKept is the most waiting values a mark leaves room for, so clearing
// the map between marks stays cheap once a large WeakMap is gone.
const waitsKept = 1024

// keep takes back the bit sets and the WeakRef list of a finished mark for the
// next one.
func (s *liveScratch) keep(live *liveSet) {
	clear(live.refs)
	s.objBits, s.strBits, s.cellBits, s.refs = live.objs, live.strs, live.cells, live.refs[:0]
}

// zeroBits returns n zero words, reusing b when it has the room.
func zeroBits(b []uint64, n int) []uint64 {
	// Clear the reused words; a short b is replaced.
	if cap(b) < n {
		return make([]uint64, n)
	}
	b = b[:n]
	clear(b)
	return b
}

// drain scans marked slots until none are left unscanned.
func (m *marker) drain() {
	// Strings hold no objects, so draining them last is enough per round.
	for len(m.objs) > 0 || len(m.strs) > 0 {
		for len(m.objs) > 0 {
			id := m.objs[len(m.objs)-1]
			m.objs = m.objs[:len(m.objs)-1]
			m.scanObj(id)
		}
		for len(m.strs) > 0 {
			id := m.strs[len(m.strs)-1]
			m.strs = m.strs[:len(m.strs)-1]
			e := m.v.Atoms.bufs.At(int(id))
			m.str(e.Left)
			m.str(e.Right)
		}
	}
}

// val marks the slot a value names, if any. A symbol is an atom, which is
// kept, and a BigInt that fits in 31 bits lives in the value itself.
func (m *marker) val(x Value) {
	switch x.Kind {
	case KindObj:
		m.obj(x.Obj())
	case KindBig:
		if x.Obj()&BigInline == 0 {
			m.obj(x.Obj())
		}
	case KindStr:
		m.str(x.Str())
	case kindCell, kindBinding:
		m.cell(x.ref)
	}
}

// cell marks closure cell c and the value it holds. A cell never holds
// another cell's index, so this does not recurse further.
func (m *marker) cell(c uint32) {
	// Mark each cell once.
	w, b := c>>6, uint64(1)<<(c&63)
	if m.live.cells[w]&b != 0 {
		return
	}
	m.live.cells[w] |= b

	// Reaching a cell a ruin collection dropped means that collection missed
	// whatever names it.
	if r := m.v.gc.ruinedCells; int(w) < len(r) && r[w]&b != 0 && m.unknown == "" {
		m.unknown = "freed closure cell (an earlier collection missed a root)"
	}
	m.val(m.v.Cells[c])
}

// weakTable takes note of a reached WeakMap's or WeakSet's table without
// marking its keys. A value is live only while its key is too, so it is marked
// now when the key is marked and otherwise waits for the key's scan.
func (m *marker) weakTable(t *OrderedMap) {
	m.live.weak = append(m.live.weak, t)
	if m.indexingWeak {
		m.indexWeakTable(t)
	}
}

// indexWeakTable registers unmarked entries of t in waiting and marks values
// whose keys are already live. Only reached on ephemeron chains deeper than two
// hops so typical weak tables allocate no waiting map at all.
func (m *marker) indexWeakTable(t *OrderedMap) {
	for i := range t.entries.Len() {
		e := t.entries.At(i)
		if e.Deleted {
			continue
		}
		switch e.Val.Kind {
		case KindUndef, KindNull, KindBool, KindNum:
			continue
		}
		key := e.Key.Obj()
		if m.live.hasObj(key) {
			m.val(e.Val)
			continue
		}
		if m.waiting == nil {
			m.waiting = make(map[Id]int)
		}
		m.waits = append(m.waits, waitingValue{e.Val, m.waiting[key]})
		m.waiting[key] = len(m.waits)
	}
}

// markLiveWeakValues marks values of live keys across every reached weak table.
func (m *marker) markLiveWeakValues() {
	for i := 0; i < len(m.live.weak); i++ {
		t := m.live.weak[i]
		for j := range t.entries.Len() {
			e := t.entries.At(j)
			if e.Deleted || !m.live.hasObj(e.Key.Obj()) {
				continue
			}
			switch e.Val.Kind {
			case KindUndef, KindNull, KindBool, KindNum:
				continue
			}
			m.val(e.Val)
		}
	}
}

// drainWeak marks values in reached weak tables whose keys are live until a
// fixpoint is reached. Flat weak tables and single-hop ephemerons settle in at
// most two passes with zero map allocations; deeper chains fall back to
// indexWeakTable so worst-case marking stays linear.
func (m *marker) drainWeak() {
	// Nothing to resolve when no weak table was reached.
	if len(m.live.weak) == 0 {
		return
	}

	// In indexed mode, weakTable and obj() already keep weak values drained.
	if m.indexingWeak {
		return
	}

	// Run up to two allocation-free fixpoint passes before falling back to
	// indexing unmarked keys in waiting.
	for round := range 2 {
		beforeObjs := len(m.objs)
		beforeWeak := len(m.live.weak)
		m.markLiveWeakValues()
		if len(m.objs) == beforeObjs && len(m.live.weak) == beforeWeak {
			m.drain()
			return
		}
		m.drain()
		if round == 1 {
			m.indexingWeak = true
			for i := 0; i < len(m.live.weak); i++ {
				m.indexWeakTable(m.live.weak[i])
			}
			m.drain()
		}
	}
}

// weakRef marks the target of a reached WeakRef only while the job that last
// read it runs. It takes note of any other unmarked target for pruneWeak.
func (m *marker) weakRef(r *WeakRefData) {
	// The job in progress counts as a holder of what it read.
	if r.kept == m.v.gc.job+1 {
		m.obj(r.Target)
	} else if r.Target != NoID && !m.live.hasObj(r.Target) {
		m.live.refs = append(m.live.refs, r)
	}
}

// finalization marks the callback of a reached FinalizationRegistry and the
// values it will receive, each counted as an entry, and takes note of the
// registry for pruneWeak. It leaves the targets and tokens unmarked.
func (m *marker) finalization(r *FinalizationData) {
	// Note the registry and count its entries.
	m.live.registries = append(m.live.registries, r)
	m.live.bytes += entryBytes * uint64(r.registered.live+r.ready.live)

	// Mark what the registry holds strongly.
	m.val(r.Callback)
	for i := range r.registered.cells {
		m.val(r.registered.cells[i].held)
	}
	for i := range r.ready.cells {
		m.val(r.ready.cells[i].held)
	}
}

// countWeak counts the weak collections' entries that survive the mark, once
// it is complete.
func (m *marker) countWeak() {
	for _, t := range m.live.weak {
		for i := range t.entries.Len() {
			if e := t.entries.At(i); !e.Deleted && m.live.hasObj(e.Key.Obj()) {
				m.live.bytes += entryBytes
			}
		}
	}
}

// cells marks each closure cell upvals names.
func (m *marker) cells(upvals []uint32) {
	for _, c := range upvals {
		m.cell(c)
	}
}

// vals marks the slots each value in xs names.
func (m *marker) vals(xs []Value) {
	for i := range xs {
		m.val(xs[i])
	}
}

// obj marks object id and queues it for scanning. It ignores NoID and any other
// id past the arena, which names no slot: a holder outside the VM can keep an
// id from before a restore that made the heap smaller.
func (m *marker) obj(id Id) {
	if uint(id) >= uint(m.v.Heap.Len()) {
		return
	}
	w, b := id>>6, uint64(1)<<(id&63)
	if m.live.objs[w]&b == 0 {
		m.live.objs[w] |= b
		m.objs = append(m.objs, id)
	}
}

// str marks string id. It counts a flat string's text at once and queues
// a rope, so the work list holds only ropes whose halves are unmarked. It
// ignores an id past the arena, as obj does.
func (m *marker) str(id StrID) {
	// Mark each slot once, counting stringBytes for it.
	if uint(id) >= uint(m.v.Atoms.bufs.Len()) {
		return
	}
	w, b := id>>6, uint64(1)<<(id&63)
	if m.live.strs[w]&b != 0 {
		return
	}
	m.live.strs[w] |= b

	// Queue a rope for its halves; count a flat string the program made
	// unless quiet leaves it out.
	if e := m.v.Atoms.bufs.At(int(id)); e.IsRope {
		m.live.bytes += stringBytes
		m.strs = append(m.strs, id)
	} else if id >= m.v.gc.baseStrs && m.quiet != quietAll && !(e.code && m.quiet == quietSource) {
		m.live.bytes += stringBytes + 2*uint64(e.ByteLen)
	}
}

// roots marks every slot the VM names outside its heap objects. Its
// completeness is what the collector's soundness rests on; the field list
// in mark_test.go fails when Vm gains a field nobody has classified here.
func (m *marker) roots() {
	// The operand stack, the frames, and the saved frames of suspended
	// coroutines. Closure cells are no roots: the local slot, frame or
	// closure that names a cell reaches it.
	v := m.v
	m.vals(v.Stack)
	for _, f := range v.Frames {
		m.frame(f)
	}
	for i := range v.Coroutines {
		m.obj(v.Coroutines[i].Promise)
		m.saved(v.Coroutines[i].Saved)
	}
	for _, e := range v.reads.table {
		m.val(e.receiver)
		m.val(e.val)
	}

	// Globals, the program's template objects, and the realm's
	// intrinsics. The constants and atoms are sourceRoots.
	m.vals(v.Globals)
	for _, x := range v.GlobalMap {
		m.val(x)
	}
	if v.GlobalObj != NoID {
		m.obj(v.GlobalObj)
	}
	for _, id := range v.templateObjs {
		m.obj(id)
	}
	m.realm()

	// Queued jobs, the jobs running now, settled host results, and the
	// promise a drive waits on.
	for i := range v.Jobs.Len() {
		m.job(v.Jobs.At(i))
	}
	for _, p := range v.Jobs.pins {
		m.job(&v.Jobs.buf[p])
	}
	for i := range v.Inbox {
		m.obj(v.Inbox[i].Promise)
		m.settlement(&v.Inbox[i].Settlement)
	}
	for _, id := range v.driveUntil {
		m.obj(id)
	}
	m.vals(v.held)

	// A pending throw or exit, the outcome, and the host's state.
	m.val(v.pendingThrow)
	m.val(v.pendingExit.Value)
	if v.Outcome != nil {
		m.val(v.Outcome.Value)
		m.val(v.Outcome.Err)
	}
	m.host()

	// The values the embedding holds outside the VM are roots.
	for _, roots := range v.extraRoots {
		roots(m.val)
	}
}

// sourceRoots marks the program's constants, the strings every atom
// names, and the shared one character strings. The mark runs them after
// the other roots have drained, so a literal or name a binding or object
// holds was counted there, as psychoscript counts a constant a value
// reaches, and one only the code holds counts nothing.
func (m *marker) sourceRoots() {
	v := m.v
	m.vals(v.Consts)
	for _, id := range v.Atoms.AtomStrs {
		m.str(id)
	}
	for _, id := range v.CharStrs {
		m.str(id)
	}
}

// realm marks the intrinsic objects the VM names by id.
func (m *marker) realm() {
	r := &m.v.Realm
	for _, id := range [...]Id{
		r.ObjectProto, r.FunctionProto, r.ArrayProto, r.StringProto,
		r.NumberProto, r.BooleanProto, r.SymbolProto, r.ErrorProto,
		r.TypeErrorProto, r.RangeErrorProto, r.SyntaxErrorProto,
		r.ReferenceErrorProto, r.AggregateErrorProto, r.PromiseProto,
		r.PromiseThen, r.FunctionCall, r.FunctionApply, r.MapProto, r.SetProto, r.GeneratorProto,
		r.ArgumentsValues, r.ArrayValues, r.ArrayToString, r.ArrayJoin, r.IterNext, r.ObjectEntries, r.AsyncGeneratorProto, r.AsyncGenNext,
		r.GeneratorFunctionProto, r.AsyncFunctionProto,
		r.AsyncGeneratorFunctionProto, r.AsyncFromSyncProto, r.AsyncIterProto,
		r.IterProto, r.URIErrorProto, r.DecoderProto, r.RegExpProto,
		r.BigIntProto, r.URLProto, r.SearchParamsProto, r.HeadersProto,
		r.BufferProto, r.IterHelperProto, r.IterHelperNext, r.DateProto, r.MathObj, r.JSONObj,
		r.CryptoObj, r.EncoderProto,
	} {
		m.obj(id)
	}
	for _, id := range r.BytesProtos {
		m.obj(id)
	}
	for _, id := range r.BytesCtors {
		m.obj(id)
	}
}

// host marks what the host side of the VM holds: queued and settled host
// calls and the objects it keeps suggestions for.
func (m *marker) host() {
	h := &m.v.Host
	for _, id := range h.Queued {
		m.obj(id)
	}
	for i := range h.ReadyTasks {
		m.obj(h.ReadyTasks[i].Promise)
		m.settlement(&h.ReadyTasks[i].Settlement)
	}
	for id := range h.Suggestions {
		m.obj(id)
	}
}

// frame marks what an active or saved frame holds beyond its stack window,
// its captured cells among them, which outlive the closure it runs.
func (m *marker) frame(f *Frame) {
	if f == nil {
		return
	}
	m.cells(f.Upvals)
	m.vals(f.Extra)
	m.obj(f.Kind.GenID)
	m.obj(f.Kind.Resume.CollectID)
}

// saved marks a suspended frame, its stack and the frames above it.
func (m *marker) saved(s *SavedFrame) {
	if s == nil {
		return
	}
	if s.Parked {
		m.frame(s.Frame)
	}
	m.vals(s.Stack)
	for _, f := range s.Above {
		m.frame(f)
	}
}

// job marks a queued or running job.
func (m *marker) job(j *Job) {
	m.reaction(&j.Reaction)
	m.val(j.Outcome.Value)
	m.val(j.Outcome.Err)
}

// reaction marks a promise reaction's handlers and the objects it settles.
func (m *marker) reaction(r *Reaction) {
	m.val(r.OnFul)
	m.val(r.OnRej)
	for _, id := range [...]Id{r.Derived, r.Target, r.Comb, r.GenID, r.Made, r.Close} {
		m.obj(id)
	}
}

// settlement marks a host settlement's value or error.
func (m *marker) settlement(s *Settlement) {
	m.val(s.Value)
	m.val(s.Err)
}

// scanObj marks what one object holds: its prototype, property values and
// accessor halves, elements and payload. Property keys are atoms, which
// are kept.
func (m *marker) scanObj(id Id) {
	// The prototype, then each property and its accessor halves.
	o := m.v.Heap.Get(id)
	m.obj(o.Proto)
	h := &m.v.Heap
	fn := o.Kind == ObjClosure || o.Kind == ObjNative || o.Kind == ObjBound
	for i := range o.Props.List {
		p := &o.Props.List[i]
		if fn && (p.Key == m.v.Names.Name || p.Key == m.v.Names.Length) {
			// A function's name and length are part of it.
			was := m.quiet
			m.quiet = quietAll
			m.val(p.Value)
			m.quiet = was
		} else {
			m.val(p.Value)
		}
		if p.acc != 0 {
			a := &h.accs[p.acc-1]
			m.val(a.get)
			m.val(a.set)
		}
	}

	// Count an object the program made, then mark the elements and the
	// kind's payload.
	if id >= m.v.gc.baseObjs {
		m.live.bytes += m.objBytes(o)
	}
	m.vals(o.Items)
	if t := o.Table(); t != nil && (o.Kind == ObjWeakMap || o.Kind == ObjWeakSet) {
		m.weakTable(t)
	} else if o.Payload != nil {
		m.payload(o.Payload)
	}

	// Mark the values WeakMaps hold under this object.
	if len(m.waiting) == 0 {
		return
	}
	for i := m.waiting[id]; i != 0; i = m.waits[i-1].next {
		m.val(m.waits[i-1].val)
	}
}

// objBytes is what object o counts in psychoscript's size model
// (heap.rs object_bytes): objectBytes, propertyBytes per own property but
// a function's name and length, and elementBytes per element, or nothing
// for a body's function object. A Map's or Set's entries count with its
// payload.
func (m *marker) objBytes(o *Obj) uint64 {
	// The function object of a program or module body is one psychoscript
	// has none of.
	if c := o.Closure(); c != nil && c.Proto.IsEntry {
		return 0
	}

	// A function's name and length are part of it.
	props := uint64(len(o.Props.List))
	if o.Kind == ObjClosure || o.Kind == ObjNative || o.Kind == ObjBound {
		for i := range o.Props.List {
			if k := o.Props.List[i].Key; k == m.v.Names.Name || k == m.v.Names.Length {
				props--
			}
		}
	}
	return objectBytes + propertyBytes*props + elementBytes*uint64(len(o.Items))
}

// payload marks what a payload holds. Each payload type of package vm is
// listed; a payload of another package must implement RefTracer.
func (m *marker) payload(p any) {
	switch d := p.(type) {
	case *ClosureData:
		m.cells(d.Upvals)
		m.obj(d.Home)
		m.val(d.This)
		m.val(d.Fields)
	case *NativeData:
		m.val(d.Data)
	case *BoundData:
		m.val(d.Target)
		m.val(d.This)
		m.vals(d.Args)
	case *ProxyData:
		m.obj(d.Target)
		m.obj(d.Handler)
	case *GenState:
		m.saved(d.Saved)
	case *AsyncGenState:
		m.saved(d.State.Saved)
		for i := range d.Queue {
			m.val(d.Queue[i].Value)
			m.obj(d.Queue[i].Promise)
		}
		m.val(d.Answer.Outcome.Value)
		m.val(d.Answer.Outcome.Err)
	case *PromiseData:
		m.val(d.Value)
		for i := range d.Reactions {
			m.reaction(&d.Reactions[i])
		}
	case *NsPath:
		m.obj(d.Parent)
	case *OrderedMap:
		// Deleted entries are marked too: they are cheap to keep, and an
		// iterator that has not passed one may still step over it. Only
		// the live ones count.
		m.live.bytes += entryBytes * uint64(d.Live)
		for i := range d.entries.Len() {
			e := d.entries.At(i)
			m.val(e.Key)
			m.val(e.Val)
		}
	case *WeakRefData:
		m.weakRef(d)
	case *FinalizationData:
		m.finalization(d)
	case *MapIterData:
		m.obj(d.Target)
	case *BytesView:
		m.obj(d.Store)
	case *ExoticIterData:
		m.obj(d.Target)
	case *asyncFromSync:
		m.obj(d.sync)
		m.val(d.next)
	case *storageBox:
		m.live.bytes += uint64(len(d.b))
	case *big.Int:
		m.live.bytes += 8 * uint64(len(d.Bits()))
	case *Failure, *DecoderData, *DateData:
		// These hold no references.
	case *freedSlot:
		// A root reached a slot an earlier collection freed: that
		// collection missed a root.
		if m.unknown == "" {
			m.unknown = "freedSlot (an earlier collection missed a root)"
		}
	case RefTracer:
		d.TraceRefs(m.val)
	default:
		if m.unknown == "" {
			m.unknown = fmt.Sprintf("%T", p)
		}
	}
}
