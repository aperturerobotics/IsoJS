package vm

// gcState is the collector's state on a VM. A collection marks what the
// roots reach (mark.go) at a safe point: a loop back-edge or the top of the
// drive loop, at the native depth a host entry declared safe. At that depth
// no native is between the host and the interpreter, so every reference the
// program can still use is in a root and none sits only in a Go local.
//
// This is stage one of the collector the never frees issue plans: a
// collection ruins what the mark did not reach instead of freeing it, so a
// missed root shows as a wrong result, a panic or a later mark reaching a
// ruined slot, never as a reused slot. Only tests request collections.
type gcState struct {
	// host is set while HostSafe runs.
	host bool
	// safe is one more than the native depth at which a collection may
	// run, or zero when no host entry in progress declared one.
	safe int
	// wanted is set while a collection is requested; the next safe point
	// runs it.
	wanted bool
	// stress requests a new collection as each one ends, so every safe
	// point collects.
	stress bool
	// runs counts the collections that completed.
	runs int
	// objs and strs are the arena lengths at the last collection; under
	// stress a safe point that allocated nothing since then skips its
	// collection, which could find only what mutation dropped.
	objs, strs int
	// err is the first failed mark: a payload with no tracer, or a root
	// that reached a ruined slot. A failed mark ruins nothing, and no
	// collection runs after it.
	err error
}

// gcRecheck is the step budget while a collection is wanted: a back-edge
// at the safe depth reaches the safe point within this many steps, and a
// stretch at a deeper depth pays one budget check per this many steps.
const gcRecheck = 64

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

// enterSafe declares that code the caller runs at native depth inner is at
// a safe point, when the host called it inside HostSafe with no native on
// the Go stack, and returns the declaration to restore once the entry
// returns.
func (v *Vm) enterSafe(inner int) int {
	prev := v.gc.safe
	if v.gc.host && v.nativeDepth == 0 {
		v.gc.safe = inner + 1
	}
	return prev
}

// StressCollect makes every safe point from now on run a collection, for
// tests that prove the roots complete.
func (v *Vm) StressCollect() {
	v.gc.stress = true
	v.requestCollect()
}

// CollectStats returns how many collections completed and the first
// failed mark, if any.
func (v *Vm) CollectStats() (runs int, err error) {
	return v.gc.runs, v.gc.err
}

// requestCollect asks the next safe point to collect. It lowers the step
// budget so the next back-edge settles it, moving budgetStart with it so
// the steps spent so far are charged unchanged.
func (v *Vm) requestCollect() {
	if v.gc.err != nil {
		return
	}
	v.gc.wanted = true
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
	if v.gc.stress && v.Heap.Len() == v.gc.objs && v.Atoms.bufs.Len() == v.gc.strs {
		return
	}
	v.collect()
}

// collect marks from the roots and ruins every slot the mark missed. It
// reads each live slot once and writes each dead slot once.
func (v *Vm) collect() {
	// Take the request, then mark; a failed mark ruins nothing and stops
	// the collector.
	v.gc.wanted = v.gc.stress
	live, err := v.markLive()
	if err != nil {
		v.gc.err = err
		v.gc.wanted, v.gc.stress = false, false
		return
	}
	v.gc.runs++
	v.ruin(&live)
	v.gc.objs, v.gc.strs = v.Heap.Len(), v.Atoms.bufs.Len()
}

// ruin overwrites every object and string slot live does not hold, and
// drops the string caches keyed by a dead slot.
func (v *Vm) ruin(live *liveSet) {
	// Objects keep their kind, so code that reads a payload by kind panics
	// on the ruined payload, and lose their prototype, so a lookup panics.
	for i := range v.Heap.Len() {
		if id := Id(i); !live.hasObj(id) {
			o := v.Heap.objs.At(i)
			*o = Obj{Proto: NoID, Kind: o.Kind, Payload: &freedSlot{}}
		}
	}

	// Strings read as freedText, which no conformance case expects.
	st := &v.Atoms
	for i := range st.bufs.Len() {
		if !live.hasStr(StrID(i)) {
			*st.bufs.At(i) = StrEntry{Text: freedText, ByteLen: len(freedText)}
		}
	}
	if st.hasExt && !live.hasStr(st.extID) {
		st.ext, st.hasExt = nil, false
	}
	if st.lastUnits != nil && !live.hasStr(st.lastUnitsID) {
		st.lastUnits = nil
	}
}
