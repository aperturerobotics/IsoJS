package vm

import "slices"

// FinalizationData is the payload of an ObjFinalization, a
// FinalizationRegistry. It holds each target and unregister token weakly and
// each held value strongly. A collection that misses a target moves its held
// value to ready and queues one job, which passes each ready value to the
// callback.
type FinalizationData struct {
	// Callback is the cleanup callback.
	Callback Value
	// id is the registry's own object, which the cleanup job names.
	id Id
	// cells is the registrations in order. An unregistered one stays as a
	// tombstone, whose target is NoID, until compact drops it.
	cells []finalizationCell
	// live is the number of cells that are not tombstones.
	live int
	// tokens holds, per unregister token, one more than the index of the
	// newest cell registered with it.
	tokens map[Id]int
	// ready is the held values of collected targets, oldest first.
	ready []Value
	// queued is set while a cleanup job for ready is queued or running.
	queued bool
}

// finalizationCell is one registration.
type finalizationCell struct {
	// target is the registered object.
	target Id
	// token is the unregister token, or NoID without one.
	token Id
	// held is the value the callback receives.
	held Value
	// next is the next older cell with the same token, as tokens counts them,
	// or zero.
	next int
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
	d.register(target, held, token)
}

// register is RegisterFinalization without the charge.
func (d *FinalizationData) register(target Id, held Value, token Id) {
	d.cells = append(d.cells, finalizationCell{target: target, token: token, held: held})
	d.live++
	d.link(len(d.cells) - 1)
}

// link adds cell i to the list of its token.
func (d *FinalizationData) link(i int) {
	// A cell without a token is on no list.
	c := &d.cells[i]
	if c.token == NoID {
		return
	}

	// Put the cell in front of the older ones.
	if d.tokens == nil {
		d.tokens = make(map[Id]int)
	}
	c.next = d.tokens[c.token]
	d.tokens[c.token] = i + 1
}

// Unregister drops every registration made with token and reports whether
// there was one. It costs the registrations it drops, and a compaction once
// tombstones outnumber the rest.
func (d *FinalizationData) Unregister(token Id) bool {
	// Find the token's cells.
	at, ok := d.tokens[token]
	if !ok {
		return false
	}
	delete(d.tokens, token)

	// Leave a tombstone for each.
	for at != 0 {
		next := d.cells[at-1].next
		d.cells[at-1] = finalizationCell{target: NoID, token: NoID}
		d.live--
		at = next
	}
	if n := len(d.cells); n > 16 && 2*d.live < n {
		d.compact()
	}
	return true
}

// compact drops the tombstones and links the remaining cells again.
func (d *FinalizationData) compact() {
	// Keep the order, and give back an array that has become mostly empty.
	d.cells = slices.DeleteFunc(d.cells, func(c finalizationCell) bool { return c.target == NoID })
	if cap(d.cells) > 64 && 4*len(d.cells) < cap(d.cells) {
		d.cells, d.tokens = slices.Clone(d.cells), nil
	}

	// Index the cells at their new places.
	clear(d.tokens)
	for i := range d.cells {
		d.link(i)
	}
}

// prune moves the held value of each target that live reports unreached to
// ready, and forgets each unreached token, whose id the sweep frees for
// another object. It costs one pass over the cells.
func (d *FinalizationData) prune(live func(Id) bool) {
	// Bury the dead targets and drop the dead tokens.
	changed := false
	for i := range d.cells {
		c := &d.cells[i]
		switch {
		case c.target == NoID:
		case !live(c.target):
			d.ready = append(d.ready, c.held)
			*c = finalizationCell{target: NoID, token: NoID}
			d.live--
			changed = true
		case c.token != NoID && !live(c.token):
			c.token = NoID
			changed = true
		}
	}
	if changed {
		d.compact()
	}
}

// queueCleanup queues the job that passes d's ready values to its callback,
// unless there is none or a job is queued already.
func (v *Vm) queueCleanup(d *FinalizationData) {
	if len(d.ready) == 0 || d.queued {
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
	for len(d.ready) > 0 {
		if r = v.cleanupPoint(); r.IsErr {
			break
		}
		held := d.ready[0]
		d.ready[0] = Value{}
		d.ready = d.ready[1:]
		if cr := v.CallCounted(d.Callback, UndefValue(), []Value{held}); cr.IsErr && (v.Fatal != nil || v.IsInterrupted()) {
			r = cr
			break
		}
	}

	// Let a later collection queue the next job.
	if len(d.ready) == 0 {
		d.ready = nil
	}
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
