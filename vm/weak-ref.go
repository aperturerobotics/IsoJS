package vm

// WeakRefData is the payload of an ObjWeakRef.
//
// The specification keeps a target alive until the end of the job that made
// the WeakRef or last read it, so two reads in one job agree. The payload
// records that job in kept, and the mark reaches the target through the
// WeakRef while the job runs. A WeakRef that is itself dropped therefore keeps
// nothing, and a long job may make any number of them.
type WeakRefData struct {
	// Target is the object referred to, or NoID once a collection found that
	// nothing else reaches it.
	Target Id
	// kept is one more than the job, as gcState.job counts them, that last
	// read Target, or zero when no job of this VM has.
	kept uint64
}

// NewWeakRef makes a WeakRef to object target with prototype proto.
func (v *Vm) NewWeakRef(proto, target Id) Value {
	return ObjValue(v.Alloc(Obj{Proto: proto, Kind: ObjWeakRef, Payload: &WeakRefData{Target: target, kept: v.gc.job + 1}}))
}

// Deref returns the target of d and keeps it until the current job ends, or
// returns undefined once the target is gone.
func (v *Vm) Deref(d *WeakRefData) Value {
	if d.Target == NoID {
		return UndefValue()
	}
	d.kept = v.gc.job + 1
	return ObjValue(d.Target)
}
