package reach

import "math"

// Roots visits every reference the VM holds outside its heap objects and cells:
// stacks, frames, globals, constants, lazily created realm prototypes, jobs,
// coroutines, host calls, and the run outcome.
func Roots(vm *VM, visit func(Ref)) {
	RootsBut(vm, false, visit)
}

// RootsBut visits all VM roots, omitting the compiled program's constants and
// dynamic prototype atoms when measuring is true so heap metering counts a
// literal only where the program stored it.
func RootsBut(vm *VM, measuring bool, visit func(Ref)) {
	// Skip tracing when no VM is provided.
	if vm == nil {
		return
	}
	t := tracer{visit: visit}

	// Execution stack, active frames, globals, session exports, and live handles.
	t.slots(vm.Stack)
	for i := range vm.Frames {
		t.frame(&vm.Frames[i])
	}
	t.vals(vm.Globals)
	if vm.Session != nil {
		t.vals(vm.Session.Exports)
	}
	t.vals(vm.Live)
	for _, store := range vm.Lends {
		t.id(store)
	}

	// Trace global map bindings and resolved global names.
	for _, entry := range vm.GlobalMap {
		t.atom(entry.Key)
		t.val(entry.Value)
	}
	for _, a := range vm.GlobalNames {
		t.atom(a)
	}
	for _, a := range vm.ResolvedGlobals {
		t.atom(a)
	}

	// Program constants, template sites, and built-in/dynamic prototype atoms.
	if !measuring {
		for i := range vm.Protos {
			p := &vm.Protos[i]
			if !p.HasPositions || p.Source != 0 {
				for _, a := range p.Atoms {
					t.atom(a)
				}
			}
		}
		t.vals(vm.Consts)
		for i := range vm.Templates {
			site := &vm.Templates[i]
			for _, v := range site.Cooked {
				if v != nil {
					t.val(*v)
				}
			}
			t.vals(site.Raw)
		}
	}

	// Lazily constructed realm prototypes and cached template objects.
	t.stdProtos(&vm.Std)
	for _, id := range vm.TemplateObjs {
		if id != nil {
			t.id(*id)
		}
	}

	// Microtask jobs, inbox promises, coroutines, and replay values.
	for i := range vm.Jobs {
		j := &vm.Jobs[i]
		switch j.Kind {
		case JobReaction:
			t.reaction(&j.Reaction)
			t.outcome(j.Outcome)
		case JobThenable:
			t.id(j.Promise)
			t.val(j.Thenable)
			t.val(j.Then)
		}
	}
	for _, p := range vm.Inbox {
		t.id(p)
	}
	for i := range vm.Coroutines {
		c := &vm.Coroutines[i]
		if c.Saved != nil {
			t.saved(c.Saved)
		}
		if c.Promise != nil {
			t.id(*c.Promise)
		}
	}
	t.vals(vm.Replay)

	// Pending conversion requests, read caches, and active iterator state.
	if vm.ConvertReq != nil {
		switch vm.ConvertReq.Kind {
		case ConvertOne:
			t.val(vm.ConvertReq.One)
		case ConvertList:
			t.vals(vm.ConvertReq.Values)
		case ConvertRead:
			t.vals(vm.ConvertReq.Reads)
		}
	}
	for _, e := range vm.Reads.Table {
		t.val(e.Receiver)
		t.val(e.Value)
	}
	t.vals(vm.Reads.Missing)
	if vm.OpenedNext != nil {
		t.id(vm.OpenedNext.Iter)
		t.val(vm.OpenedNext.Next)
	}

	// Host bridge state: queued calls, in-flight tasks, modules, and namespaces.
	h := &vm.Host
	for _, q := range h.Queued {
		t.id(q.Primary)
		t.id(q.Promise)
	}
	for _, tag := range h.TaskTags {
		t.id(tag)
	}
	for _, p := range h.CallPromises {
		t.id(p)
	}
	for _, p := range h.RestartIds {
		t.id(p)
	}
	for _, id := range h.Suggestions {
		t.id(id)
	}

	// Trace unhandled rejections, loaded modules, namespaces, and final outcome.
	if h.PromiseLike != nil {
		t.id(*h.PromiseLike)
	}
	for _, u := range h.Unhandled {
		t.id(u.Promise)
		t.val(u.Reason)
	}
	t.vals(h.ModulesLoaded)
	t.vals(h.Namespaces)
	for _, a := range h.HostNamespaces {
		t.atom(a)
	}
	if vm.Outcome != nil {
		t.outcome(*vm.Outcome)
	}
}

// Children visits every reference an object holds: its prototype, its
// properties, and all references retained by its kind.
func Children(o *Obj, visit func(Ref)) {
	if o == nil {
		return
	}
	Head(o, visit)
	Bulk(o, 0, math.MaxInt, visit)
}

// Head visits the references an object holds apart from its Bulk slots.
func Head(o *Obj, visit func(Ref)) {
	if o == nil {
		return
	}
	t := tracer{visit: visit}
	t.head(o)
}

// Bulk visits the object's bulk slots in [from, to): its own properties (key
// and value), followed by its elements or map/set entries. WeakMap and WeakSet
// entries are ephemerons and are omitted here.
func Bulk(o *Obj, from, to int, visit func(Ref)) {
	BulkOf(o, true, from, to, visit)
}

// BulkOf visits the object's bulk slots in [from, to). When ephemerons is
// false, WeakMap and WeakSet entries are traced like regular Map/Set entries.
func BulkOf(o *Obj, ephemerons bool, from, to int, visit func(Ref)) {
	// Guard against nil objects or empty ranges.
	if o == nil || from >= to {
		return
	}
	t := tracer{visit: visit}

	// Visit own property keys and values within [from, to).
	props := o.Props
	for _, p := range sliceRange(props, from, to) {
		t.atom(p.Key)
		t.val(p.Value)
	}

	// Shift the requested range past own properties into element or table slots.
	propLen := len(props)
	from = satSub(from, propLen)
	to = satSub(to, propLen)
	if from >= to {
		return
	}

	// Visit kind-specific bulk entries in the remaining range.
	switch o.Kind {
	case KindArray, KindArguments, KindListIter:
		t.vals(sliceRange(o.Items, from, to))
	case KindMap, KindSet:
		for _, slot := range sliceRange(o.MapSlots, from, to) {
			if slot.Occupied {
				t.val(slot.Key)
				t.val(slot.Value)
			}
		}
	case KindWeakMap, KindWeakSet:
		if !ephemerons {
			for _, slot := range sliceRange(o.MapSlots, from, to) {
				if slot.Occupied {
					t.val(slot.Key)
					t.val(slot.Value)
				}
			}
		}
	}
}

// BulkLenOf returns the total number of bulk slots BulkOf exposes for o.
func BulkLenOf(o *Obj, ephemerons bool) int {
	// Sum own properties and kind-specific bulk slots.
	if o == nil {
		return 0
	}
	n := len(o.Props)
	switch o.Kind {
	case KindArray, KindArguments, KindListIter:
		n += len(o.Items)
	case KindMap, KindSet:
		n += len(o.MapSlots)
	case KindWeakMap, KindWeakSet:
		if !ephemerons {
			n += len(o.MapSlots)
		}
	}
	return n
}

// sliceRange clamps [from, to) to [0, len(s)] without panicking.
func sliceRange[T any](s []T, from, to int) []T {
	// Clamp both bounds into [0, n], and return nil for an empty range.
	n := len(s)
	if from < 0 {
		from = 0
	}
	if from > n {
		from = n
	}
	if to < 0 {
		to = 0
	}
	if to > n {
		to = n
	}
	if from >= to {
		return nil
	}
	return s[from:to]
}

// satSub performs saturating non-negative subtraction.
func satSub(a, b int) int {
	if a <= b {
		return 0
	}
	return a - b
}

type tracer struct {
	visit func(Ref)
}

func (t *tracer) id(id Id)      { t.visit(ObjRef(id)) }
func (t *tracer) atom(a Atom)   { t.visit(AtomRef(a)) }
func (t *tracer) cell(c uint32) { t.visit(CellRef(c)) }

func (t *tracer) val(v Value) {
	switch v.Kind {
	case ValObj:
		t.visit(ObjRef(v.Obj))
	case ValBig:
		if v.BigOnHeap {
			t.visit(ObjRef(v.Obj))
		}
	case ValStr:
		t.visit(StrRef(v.Str))
	}
}

func (t *tracer) vals(vs []Value) {
	for _, v := range vs {
		t.val(v)
	}
}

func (t *tracer) slots(slots []Slot) {
	for _, s := range slots {
		if s.HasCellIndex() {
			t.cell(uint32(s.Raw))
		}
		t.val(s.Value)
	}
}

func (t *tracer) frame(f *Frame) {
	t.vals(f.Extra)
	for _, c := range f.Upvals {
		t.cell(c)
	}
	if f.Kind == FrameGenerator {
		t.id(f.Generator)
		if f.Resume == ResumeCollect {
			t.id(f.Collect)
		}
	}
}

func (t *tracer) saved(s *SavedFrame) {
	if s.Frame != nil {
		t.frame(s.Frame)
	}
	for i := range s.Above {
		t.frame(&s.Above[i])
	}
	t.slots(s.Stack)
}

func (t *tracer) genState(g *GenState) {
	if (g.Kind == GenSuspended || g.Kind == GenRunning) && g.Saved != nil {
		t.saved(g.Saved)
	}
}

func (t *tracer) outcome(o Outcome) {
	t.val(o.Value)
}

func (t *tracer) stdProtos(s *StdProtos) {
	fixed := [17]Id{
		s.RegExp,
		s.Date,
		s.Uint8,
		s.Buffer,
		s.TextEncoder,
		s.TextDecoder,
		s.WeakMap,
		s.WeakSet,
		s.IteratorHelper,
		s.URIError,
		s.URL,
		s.Params,
		s.Headers,
		s.ArrayBuffer,
		s.DataView,
		s.BigInt,
		s.Crypto,
	}
	for _, id := range fixed {
		t.id(id)
	}
	for _, id := range s.Typed {
		t.id(id)
	}
}

func (t *tracer) reaction(r *Reaction) {
	switch r.Kind {
	case ReactionThen:
		t.val(r.OnFul)
		t.val(r.OnRej)
		t.id(r.Derived)
	case ReactionAwait, ReactionProgram:
		// No object references.
	case ReactionCross, ReactionResolve, ReactionComb, ReactionAwaitGen, ReactionGenReturn:
		t.id(r.Target)
	case ReactionFinally:
		t.val(r.Cleanup)
		t.id(r.Derived)
	case ReactionRestore:
		t.id(r.Derived)
		t.outcome(r.Outcome)
	case ReactionFromSync:
		t.id(r.Target)
		if r.Close != nil {
			t.id(*r.Close)
		}
	}
}

func (t *tracer) head(o *Obj) {
	if o.Proto != nil {
		t.id(*o.Proto)
	}
	switch o.Kind {
	case KindOrdinary,
		KindArray,
		KindArguments,
		KindListIter,
		KindMap,
		KindSet,
		KindWeakMap,
		KindWeakSet,
		KindError,
		KindRegExp,
		KindDate,
		KindTextDecoder,
		KindHeaders,
		KindBigInt,
		KindStorage:
		// No additional head references beyond prototype.
	case KindStrIter:
		t.val(StrValue(o.StrIterStr))
	case KindBytes:
		t.id(o.BytesStore)
	case KindHostItems:
		t.val(o.HostItems[0])
		t.val(o.HostItems[1])
		t.val(o.HostItems[2])
	case KindNamespace:
		t.atom(o.Namespace.Name)
		if !o.Namespace.IsRoot {
			t.id(o.Namespace.Parent)
		}
	case KindClosure:
		t.val(o.Closure.This)
		t.val(o.Closure.Home)
		t.val(o.Closure.Fields)
		for _, c := range o.Closure.Upvals {
			t.cell(c)
		}
	case KindNative:
		t.atom(o.NativeName)
		t.val(o.NativeData)
	case KindBound:
		t.val(o.Bound.Target)
		t.val(o.Bound.This)
		t.vals(o.Bound.Args)
	case KindPromise:
		if o.Promise.State == PromiseFulfilled || o.Promise.State == PromiseRejected {
			t.val(o.Promise.Result)
		}
		for i := range o.Promise.Reactions {
			t.reaction(&o.Promise.Reactions[i])
		}
	case KindGenerator:
		t.genState(&o.Generator)
	case KindArrayIter, KindMapIter, KindExoticIter:
		t.id(o.IterTarget)
	case KindResolvers:
		t.id(o.ResolversProm)
	case KindCross:
		t.vals(o.CrossValues)
	case KindCombinator:
		t.id(o.Combinator.Promise)
		t.vals(o.Combinator.Values)
	case KindIterHelper:
		h := &o.IterHelper
		t.val(h.Iter)
		t.val(h.Next)
		t.val(h.Site)
		switch h.Op {
		case HelperMap, HelperFilter:
			t.val(h.Fn)
		case HelperFlatMap:
			t.val(h.Fn)
			if h.HasInner {
				t.val(h.InnerA)
				t.val(h.InnerB)
			}
		}
	case KindURL:
		t.id(o.URLParams)
	case KindSearchParams:
		if o.SearchURL != nil {
			t.id(*o.SearchURL)
		}
	case KindAsyncGenerator:
		t.genState(&o.AsyncGen.State)
		for _, req := range o.AsyncGen.Queue {
			t.val(req.Value)
			t.id(req.Promise)
		}
	case KindAccessor:
		t.val(o.AccessorGet)
		t.val(o.AccessorSet)
	case KindAsyncFromSync:
		t.id(o.AsyncSyncId)
		t.val(o.AsyncSyncNext)
	}
}
