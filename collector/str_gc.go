package collector

import "unsafe"

// StrGc holds the collector's state for strings and atoms. It lives inside the
// string table so allocation paths can reach it directly.
type StrGc struct {
	phase Phase
	// Free lists freed string slots available for reuse.
	Free []StrId
	// Color holds the per-string mark color for the active cycle.
	Color []uint8
	// Debt counts allocations not yet paid for by collector work; the VM reads
	// it because string allocation cannot request a safe point itself.
	Debt int
	// Reused counts freed string slots reused since the last heap charge.
	Reused int
	// Wanted reports that the VM should check the debt or the threshold.
	Wanted bool
	// Sweep is the [from, to) string slot range the sweep visits.
	Sweep [2]int
	// AtomFree lists freed atoms whose IDs the interner reuses.
	AtomFree []Atom
	// AtomSweep is the [from, to) atom range the sweep visits: atoms made after
	// the fresh runtime and before marking ended.
	AtomSweep [2]int
	// GrowLive records, per shared buffer at cycle start, whether a live string points into it.
	GrowLive []bool
	// Retired flags retired short-string buffers whose survivors are copied out at the sweep.
	Retired []bool
	// GrowFree lists freed shared buffer indices.
	GrowFree []int
	// WtfFree lists freed indices in the WTF-16 side table.
	WtfFree []uint32

	// auxTrim is the active post-sweep arena trim state machine, if any.
	auxTrim *auxTrim
}

// idleStrGc is the shared read-only state reported by an uninitialized LazyStrGc.
var idleStrGc = &StrGc{phase: PhaseIdle}

// NewStrGc returns an idle string collector with no reserved tables.
func NewStrGc() *StrGc {
	return &StrGc{phase: PhaseIdle}
}

// Phase returns the current string collector phase.
func (s *StrGc) Phase() Phase {
	return s.phase
}

// SetPhase sets the current string collector phase.
func (s *StrGc) SetPhase(p Phase) {
	s.phase = p
}

// BufsFreeLen returns the free string slots across Free and any active string-slot trim.
func (s *StrGc) BufsFreeLen() int {
	if s.auxTrim != nil && s.auxTrim.kind == auxBufs {
		return s.auxTrim.bufs.free
	}
	return len(s.Free)
}

// AtomFreeLen returns the free atom slots across AtomFree and any active atom trim.
func (s *StrGc) AtomFreeLen() int {
	if s.auxTrim != nil && s.auxTrim.kind == auxAtoms {
		return s.auxTrim.atoms.free
	}
	return len(s.AtomFree)
}

// GrowFreeLen returns the free shared buffers across GrowFree and any active buffer trim.
func (s *StrGc) GrowFreeLen() int {
	if s.auxTrim != nil && s.auxTrim.kind == auxGrow {
		return s.auxTrim.grow.free
	}
	return len(s.GrowFree)
}

// WtfFreeLen returns the free WTF-16 entries across WtfFree and any active WTF-16 trim.
func (s *StrGc) WtfFreeLen() int {
	if s.auxTrim != nil && s.auxTrim.kind == auxWtf {
		return s.auxTrim.wtf.free
	}
	return len(s.WtfFree)
}

// TableBytes returns the bytes reserved by the collector struct, its mark and
// free tables, and any active auxiliary trim state.
func (s *StrGc) TableBytes() int {
	bytes := int(unsafe.Sizeof(*s)) +
		sliceBytes(s.Free) +
		sliceBytes(s.Color) +
		sliceBytes(s.AtomFree) +
		sliceBytes(s.GrowLive) +
		sliceBytes(s.Retired) +
		sliceBytes(s.GrowFree) +
		sliceBytes(s.WtfFree)
	if s.auxTrim != nil {
		bytes += s.auxTrim.heapBytes()
	}
	return bytes
}

// Clone returns a deep copy of s that shares no backing storage with it.
func (s *StrGc) Clone() *StrGc {
	// Duplicate all slice tables and any active auxiliary trim state.
	cp := *s
	cp.Free = cloneSlice(s.Free)
	cp.Color = cloneSlice(s.Color)
	cp.AtomFree = cloneSlice(s.AtomFree)
	cp.GrowLive = cloneSlice(s.GrowLive)
	cp.Retired = cloneSlice(s.Retired)
	cp.GrowFree = cloneSlice(s.GrowFree)
	cp.WtfFree = cloneSlice(s.WtfFree)

	// Deep-copy active auxiliary trim state if present.
	if s.auxTrim != nil {
		cp.auxTrim = s.auxTrim.clone()
	}
	return &cp
}

// clone returns a deep copy of the auxiliary trim state.
func (a *auxTrim) clone() *auxTrim {
	// Duplicate each ListTrim's backing slice so trim progress is independent.
	cp := *a
	cp.grow.old = cloneSlice(a.grow.old)
	cp.bufs.old = cloneSlice(a.bufs.old)
	cp.atoms.old = cloneSlice(a.atoms.old)
	cp.cells.old = cloneSlice(a.cells.old)
	cp.wtf.old = cloneSlice(a.wtf.old)
	return &cp
}

// cloneSlice copies s with exact capacity (preserving nil and TableBytes parity).
func cloneSlice[T any](s []T) []T {
	if s == nil {
		return nil
	}
	return append(make([]T, 0, len(s)), s...)
}

// LazyStrGc defers allocating string collector state until the first mutable
// access, so short runs that never collect strings reserve nothing. Until
// then it reads as an idle collector.
type LazyStrGc struct {
	gc *StrGc
}

// NewLazyStrGc returns an uninitialized LazyStrGc.
func NewLazyStrGc() LazyStrGc {
	return LazyStrGc{}
}

// IsInit reports whether the collector state has been allocated.
func (l *LazyStrGc) IsInit() bool {
	return l.gc != nil
}

// GetMut returns the collector state, or nil when it has not been allocated.
func (l *LazyStrGc) GetMut() *StrGc {
	return l.gc
}

// Deref returns the collector state for reading. Before initialization it
// returns a shared idle StrGc that callers must not modify.
func (l *LazyStrGc) Deref() *StrGc {
	if l.gc == nil {
		return idleStrGc
	}
	return l.gc
}

// DerefMut returns the collector state for writing, allocating it on first use.
func (l *LazyStrGc) DerefMut() *StrGc {
	if l.gc == nil {
		l.gc = NewStrGc()
	}
	return l.gc
}

// TableBytes returns the bytes reserved by the collector state, or 0 when uninitialized.
func (l *LazyStrGc) TableBytes() int {
	if l.gc == nil {
		return 0
	}
	return l.gc.TableBytes()
}

// TakeReused drains the count of string slots reused since the last heap
// charge without initializing the collector state.
func (l *LazyStrGc) TakeReused() int {
	// Fast-path uninitialized state without allocating StrGc.
	if l.gc == nil {
		return 0
	}
	n := l.gc.Reused
	l.gc.Reused = 0
	return n
}

// BufsFreeLen returns the free string slots without initializing the collector state.
func (l *LazyStrGc) BufsFreeLen() int {
	if l.gc == nil {
		return 0
	}
	return l.gc.BufsFreeLen()
}

// AtomFreeLen returns the free atom slots without initializing the collector state.
func (l *LazyStrGc) AtomFreeLen() int {
	if l.gc == nil {
		return 0
	}
	return l.gc.AtomFreeLen()
}

// Clone returns a deep copy; an uninitialized LazyStrGc clones to another uninitialized one.
func (l *LazyStrGc) Clone() LazyStrGc {
	if l.gc == nil {
		return LazyStrGc{}
	}
	return LazyStrGc{gc: l.gc.Clone()}
}
