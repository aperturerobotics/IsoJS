package vm

import "slices"

// FinalizationData is the payload of an ObjFinalization, a
// FinalizationRegistry. It holds each target and unregister token weakly and
// each held value strongly. A collection that misses a target moves its
// registration to ready and queues one job, which passes each ready value to the
// callback. Until that call the token still unregisters it.
type FinalizationData struct {
	// Callback is the cleanup callback.
	Callback Value
	// id is the registry's own object, which the cleanup job names.
	id Id
	// registered is the registrations whose target no collection has missed.
	registered finalizationList
	// ready is the registrations of collected targets, oldest first. Their
	// target is NoID.
	ready finalizationList
	// queued is set while a cleanup job for ready is queued or running.
	queued bool
}

// finalizationList is registrations in order, which a token finds without a
// search.
type finalizationList struct {
	// cells is the registrations. A dropped one stays as a tombstone until
	// compact removes it.
	cells []finalizationCell
	// head is an index that only tombstones come before.
	head int
	// live is the number of cells that are not tombstones.
	live int
	// tokens holds, per unregister token, one more than the index of the
	// newest cell registered with it, which is never a tombstone.
	tokens map[Id]int
}

// finalizationCell is one registration.
type finalizationCell struct {
	// target is the registered object, or NoID once it was collected.
	target Id
	// token is the unregister token, or NoID without one.
	token Id
	// held is the value the callback receives.
	held Value
	// next is the next older cell with the same token, as tokens counts them,
	// or zero.
	next int
	// dropped is set on a tombstone, which holds nothing else.
	dropped bool
}

// NewFinalizationRegistry makes a FinalizationRegistry with prototype proto
// that passes held values to callback.
func (v *Vm) NewFinalizationRegistry(proto Id, callback Value) Value {
	d := &FinalizationData{Callback: callback}
	d.id = v.Alloc(Obj{Proto: proto, Kind: ObjFinalization, Payload: d})
	return ObjValue(d.id)
}

// RegisterFinalization adds target to registry d with the value its cleanup
// receives, and charges the heap meter for the entry. The token, NoID for none,
// is what Unregister finds it by.
func (v *Vm) RegisterFinalization(d *FinalizationData, target Id, held Value, token Id) {
	v.chargeHeap(entryBytes)
	d.registered.add(target, held, token)
}

// Unregister drops every registration made with token whose value the callback
// has not received, those of collected targets included, and reports whether
// there was one.
func (d *FinalizationData) Unregister(token Id) bool {
	registered, ready := d.registered.drop(token), d.ready.drop(token)
	return registered || ready
}

// add puts a registration at the end of the list.
func (l *finalizationList) add(target Id, held Value, token Id) {
	l.cells = append(l.cells, finalizationCell{target: target, token: token, held: held})
	l.live++
	l.link(len(l.cells) - 1)
}

// link adds cell i to the chain of its token.
func (l *finalizationList) link(i int) {
	// A cell without a token is on no chain.
	c := &l.cells[i]
	if c.token == NoID {
		return
	}

	// Put the cell in front of the older ones.
	if l.tokens == nil {
		l.tokens = make(map[Id]int)
	}
	c.next = l.tokens[c.token]
	l.tokens[c.token] = i + 1
}

// bury makes cell i, which is not one yet, a tombstone.
func (l *finalizationList) bury(i int) {
	l.cells[i] = finalizationCell{target: NoID, token: NoID, dropped: true}
	l.live--
}

// drop buries every cell with token and reports whether there was one. It
// costs the cells it buries, and a compaction once tombstones outnumber the
// rest.
func (l *finalizationList) drop(token Id) bool {
	// Find the token's cells.
	at, ok := l.tokens[token]
	if !ok {
		return false
	}
	delete(l.tokens, token)

	// Bury each. The chain ends early at a cell take has buried, since take
	// buries the oldest first.
	for at != 0 && !l.cells[at-1].dropped {
		next := l.cells[at-1].next
		l.bury(at - 1)
		at = next
	}
	l.trim()
	return true
}

// take buries the oldest cell of a list that has one and returns its held
// value. Over the life of the list it costs constant time per cell.
func (l *finalizationList) take() Value {
	// Pass the tombstones in front.
	for l.cells[l.head].dropped {
		l.head++
	}

	// A newer cell with the same token still leads to this one, where drop
	// ends its walk.
	c := l.cells[l.head]
	if c.token != NoID && l.tokens[c.token] == l.head+1 {
		delete(l.tokens, c.token)
	}
	l.bury(l.head)
	l.head++
	l.trim()
	return c.held
}

// trim compacts the list once tombstones outnumber the rest. An emptied list
// starts over, and gives back its storage unless that is small.
func (l *finalizationList) trim() {
	switch n := len(l.cells); {
	case l.live == 0 && cap(l.cells) > 64:
		*l = finalizationList{}
	case l.live == 0:
		l.cells, l.head = l.cells[:0], 0
	case n > 16 && 2*l.live < n:
		l.compact()
	}
}

// compact removes the tombstones and links the remaining cells again.
func (l *finalizationList) compact() {
	// Keep the order, and give back an array that has become mostly empty.
	l.cells, l.head = slices.DeleteFunc(l.cells, func(c finalizationCell) bool { return c.dropped }), 0
	if cap(l.cells) > 64 && 4*len(l.cells) < cap(l.cells) {
		l.cells, l.tokens = slices.Clone(l.cells), nil
	}

	// Index the cells at their new places.
	clear(l.tokens)
	for i := range l.cells {
		l.link(i)
	}
}

// prune moves each registration whose target live reports unreached to ready,
// and forgets each unreached token, whose id the sweep frees for another
// object. It costs one pass over the cells of both lists.
func (d *FinalizationData) prune(live func(Id) bool) {
	// Forget the dead tokens first, so none moves to ready.
	d.registered.forgetTokens(live)
	d.ready.forgetTokens(live)

	// Move the dead targets.
	l, moved := &d.registered, false
	for i := range l.cells {
		if c := l.cells[i]; !c.dropped && !live(c.target) {
			d.ready.add(NoID, c.held, c.token)
			l.bury(i)
			moved = true
		}
	}
	if moved {
		l.compact()
	}
}

// forgetTokens clears each token that live reports unreached.
func (l *finalizationList) forgetTokens(live func(Id) bool) {
	changed := false
	for i := range l.cells {
		if c := &l.cells[i]; c.token != NoID && !live(c.token) {
			c.token, changed = NoID, true
		}
	}
	if changed {
		l.compact()
	}
}

// queueCleanup queues the job that passes d's ready values to its callback,
// unless there is none or a job is queued already.
func (v *Vm) queueCleanup(d *FinalizationData) {
	if d.ready.live == 0 || d.queued {
		return
	}
	d.queued = true
	v.Jobs.Push(Job{Kind: JobReaction, Reaction: Reaction{Kind: ReactionCleanup, Target: d.id}})
}

// runCleanup passes each ready value of registry d to its callback, those a
// collection adds meanwhile included. An error the callback throws is dropped,
// as a rejection that nothing handles is, and the next value still gets its
// call. An interrupt or a limit stops it, between two calls or inside one, and is
// the error it returns. The remaining values stay ready, and the next collection
// queues another job for them.
func (v *Vm) runCleanup(d *FinalizationData) Res {
	// Take each value off before its call, which may run a collection.
	r := Ok(UndefValue())
	for d.ready.live > 0 {
		if r = v.cleanupPoint(); r.IsErr {
			break
		}
		held := d.ready.take()
		if cr := v.CallCounted(d.Callback, UndefValue(), []Value{held}); cr.IsErr && (v.Fatal != nil || v.IsInterrupted()) {
			r = cr
			break
		}
	}

	// Let a later collection queue the next job.
	d.queued = false
	return r
}

// cleanupPoint is the check before each callback of a cleanup job, which may
// make any number of them: a safe point, since the job holds no Value in a Go
// local there, then a step and one look at the clock, since a callback that
// spends its time in a native takes few steps.
func (v *Vm) cleanupPoint() Res {
	if v.gc.wanted {
		v.safePoint()
	}
	if v.tickDue() {
		if errVal := v.tick(); errVal != nil {
			return ErrRes(*errVal)
		}
	}
	return v.CheckTime()
}

// dropJob releases the job a driver took and then could not run, because an
// interrupt or a limit stopped the run first. A registry whose cleanup job it
// was may queue another.
func (v *Vm) dropJob(job *Job) {
	if job.Kind == JobReaction && job.Reaction.Kind == ReactionCleanup {
		v.Heap.Get(job.Reaction.Target).Finalization().queued = false
	}
	v.Jobs.Release()
}
