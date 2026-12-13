package collector

import (
	"math"
	"strings"
)

// StringTable stores strings, interned property-name atoms, shared short-string
// grow buffers, and WTF-16 side buffers alongside lazy string GC state.
type StringTable struct {
	// Bufs holds the string buffers.
	Bufs []StrBuf
	// AtomStr maps each atom to the string that holds its text.
	AtomStr []StrId
	// AtomIndex holds the array index each atom spells, or math.MaxUint32 for
	// none.
	AtomIndex []uint32
	// Map maps string text to its atom.
	Map map[string]Atom
	// MapCap tracks the peak Map size since creation or last rebuild for 4x hysteresis shrinking.
	MapCap int
	// Grow holds the shared buffers that short strings are packed into.
	Grow []string
	// Arena is the index of the grow buffer being filled, or NoGrow.
	Arena uint32
	// Wtf holds the UTF-16 code units of carrier strings.
	Wtf [][]uint16
	// GcLimit is the buffer count below which allocation appends without polling
	// the collector.
	GcLimit int
	// Metered reports whether reuse of freed slots is counted.
	Metered bool
	// Gc is the lazily built collector state of the table.
	Gc LazyStrGc
}

// NewStringTable constructs an empty StringTable with initial GC limits.
func NewStringTable() *StringTable {
	return &StringTable{
		Map:     make(map[string]Atom),
		Arena:   NoGrow,
		GcLimit: FirstLimit(),
	}
}

// Get returns the text stored at string slot id.
func (s *StringTable) Get(id StrId) string {
	return s.Bufs[id].Text
}

// Push inserts a string into the table, reusing a freed slot via PushSlow when
// past GcLimit or appending directly on the fast path.
func (s *StringTable) Push(text string, grow uint32) StrId {
	// Use the fast append path below GcLimit; otherwise try reusing a freed slot.
	if len(s.Bufs) < s.GcLimit {
		id := StrId(len(s.Bufs))
		s.Bufs = append(s.Bufs, StrBuf{Text: text, Grow: grow})
		return id
	}
	if id, ok := s.PushSlow(grow); ok {
		s.Bufs[id] = StrBuf{Text: text, Grow: grow}
		return id
	}
	id := StrId(len(s.Bufs))
	s.Bufs = append(s.Bufs, StrBuf{Text: text, Grow: grow})
	return id
}

// PushWtf inserts a string backed by a WTF-16 unit slice.
func (s *StringTable) PushWtf(text string, units []uint16) StrId {
	// Allocate a WTF-16 side slot and bind it to a newly pushed string.
	w := s.ReuseWtf(units)
	id := s.Push(text, NoGrow)
	s.Bufs[id].WtfIdx = w
	s.Bufs[id].HasWtf = true
	return id
}

// InternAtom returns the existing Atom for text (shading it during an active cycle)
// or allocates a new Atom bound to string slot id.
func (s *StringTable) InternAtom(text string, id StrId) Atom {
	if a, ok := s.Map[text]; ok {
		if s.Gc.Deref().phase != PhaseIdle {
			return s.ShadeAtom(a)
		}
		return a
	}
	if len(s.Bufs) < s.GcLimit && s.AtomFreeLen() == 0 {
		a := Atom(len(s.AtomStr))
		s.AtomStr = append(s.AtomStr, id)
		s.AtomIndex = append(s.AtomIndex, parseArrayIndex(text))
		s.Map[text] = a
		if len(s.Map) > s.MapCap {
			s.MapCap = len(s.Map)
		}
		return a
	}
	return s.InsertAtomSlow(text, id)
}

// AtLimit reports whether live string slots have reached or exceeded limit.
func (s *StringTable) AtLimit(limit int) bool {
	return len(s.Bufs)-s.BufsFreeLen() >= limit
}

// TakeReused drains freed string slots reused since the last heap charge
// without initializing LazyStrGc.
func (s *StringTable) TakeReused() int {
	return s.Gc.TakeReused()
}

// BufsFreeLen returns free string slots across Free and any active auxBufs trim.
func (s *StringTable) BufsFreeLen() int {
	return s.Gc.BufsFreeLen()
}

// AtomFreeLen returns free atom slots across AtomFree and any active auxAtoms trim.
func (s *StringTable) AtomFreeLen() int {
	return s.Gc.AtomFreeLen()
}

// HasFreeGrow reports whether any shared grow buffer slot is available for reuse.
func (s *StringTable) HasFreeGrow() bool {
	gc := s.Gc.Deref()
	return len(gc.GrowFree) > 0 || (gc.auxTrim != nil && gc.auxTrim.kind == auxGrow)
}

// HasFreeWtf reports whether any WTF-16 side slot is available for reuse.
func (s *StringTable) HasFreeWtf() bool {
	gc := s.Gc.Deref()
	return len(gc.WtfFree) > 0 || (gc.auxTrim != nil && gc.auxTrim.kind == auxWtf)
}

// PauseFree temporarily detaches string free lists so allocations append at the end.
func (s *StringTable) PauseFree() PausedStrFree {
	// Detach any active free list or auxBufs trim without initializing LazyStrGc.
	gc := s.Gc.GetMut()
	if gc == nil {
		return PausedStrFree{}
	}
	var free []StrId
	if len(gc.Free) > 0 {
		free = gc.Free
		gc.Free = nil
	}
	var trim *auxTrim
	if gc.auxTrim != nil && gc.auxTrim.kind == auxBufs {
		trim = gc.auxTrim
		gc.auxTrim = nil
	}
	return PausedStrFree{free: free, trim: trim}
}

// ResumeFree restores free-list state saved by PauseFree.
func (s *StringTable) ResumeFree(p PausedStrFree) {
	if p.free != nil {
		gc := s.Gc.DerefMut()
		gc.Free = p.free
	}
	if p.trim != nil {
		gc := s.Gc.DerefMut()
		gc.auxTrim = p.trim
	}
}

// ReuseGrow stores shared buffer buf in a freed grow slot (marking it live for
// the active cycle) or appends a new slot if none are free.
func (s *StringTable) ReuseGrow(buf string) int {
	// Take a reusable grow slot from the trim batch or the free list.
	arena := int(s.Arena)
	gc := s.Gc.DerefMut()
	var (
		g  int
		ok bool
	)
	if gc.auxTrim != nil && gc.auxTrim.kind == auxGrow {
		g, ok = gc.auxTrim.grow.take(&gc.GrowFree, func(idx int) bool {
			return idx < len(gc.GrowLive) && !gc.GrowLive[idx] && idx != arena && len(s.Grow[idx]) == 0
		})
	} else if n := len(gc.GrowFree); n > 0 {
		g = gc.GrowFree[n-1]
		gc.GrowFree = gc.GrowFree[:n-1]
		ok = true
	}

	// Append a new buffer when no slot can be reused.
	if !ok {
		s.Grow = append(s.Grow, buf)
		return len(s.Grow) - 1
	}

	// Mark the slot live and not retired, then store the buffer in it.
	if g < len(gc.GrowLive) {
		gc.GrowLive[g] = true
	}
	if g < len(gc.Retired) {
		gc.Retired[g] = false
	}
	s.Grow[g] = buf
	return g
}

// ReuseWtf stores units in a cleared WTF-16 slot or appends a new slot.
func (s *StringTable) ReuseWtf(units []uint16) uint32 {
	// Append a new carrier buffer when none is free, otherwise start taking a free
	// one.
	if !s.HasFreeWtf() {
		s.Wtf = append(s.Wtf, units)
		return uint32(len(s.Wtf) - 1)
	}
	gc := s.Gc.DerefMut()
	var (
		w  uint32
		ok bool
	)
	if gc.auxTrim != nil && gc.auxTrim.kind == auxWtf {
		w, ok = gc.auxTrim.wtf.take(&gc.WtfFree, func(idx int) bool {
			return idx < len(s.Wtf) && len(s.Wtf[idx]) == 0
		})
	} else if n := len(gc.WtfFree); n > 0 {
		w = gc.WtfFree[n-1]
		gc.WtfFree = gc.WtfFree[:n-1]
		ok = true
	}
	if !ok {
		s.Wtf = append(s.Wtf, units)
		return uint32(len(s.Wtf) - 1)
	}
	s.Wtf[w] = units
	return w
}

// ReleaseWtfBuilder clears a temporary WTF-16 builder slot and returns it to WtfFree.
func (s *StringTable) ReleaseWtfBuilder(w int) {
	s.Wtf[w] = nil
	if s.Gc.IsInit() || len(s.Wtf) >= GrowShrinkFloor {
		gc := s.Gc.DerefMut()
		if gc.auxTrim != nil && gc.auxTrim.kind == auxWtf {
			// Stop downward scanning so advance() cannot absorb w into [lo, hi).
			gc.auxTrim.wtf.scanning = false
			gc.auxTrim.wtf.free++
		}
		gc.WtfFree = append(gc.WtfFree, uint32(w))
	}
}

// PushSlow handles string allocation past GcLimit: records debt, keeps the
// string's shared buffer live during an active cycle, and returns a reused slot if available.
func (s *StringTable) PushSlow(grow uint32) (StrId, bool) {
	// Record the allocation as collector debt and keep the grow buffer alive
	// during a cycle.
	gc := s.Gc.DerefMut()
	gc.Debt++
	gc.Wanted = true
	if gc.phase != PhaseIdle && int(grow) < len(gc.GrowLive) {
		gc.GrowLive[grow] = true
	}

	// Take a free string slot from the trim batch or the free list.
	var (
		id StrId
		ok bool
	)
	if gc.auxTrim != nil && gc.auxTrim.kind == auxBufs {
		id, ok = gc.auxTrim.bufs.take(&gc.Free, func(i int) bool {
			return i < len(gc.Color) && gc.Color[i] == ColorFree
		})
	} else if n := len(gc.Free); n > 0 {
		id = gc.Free[n-1]
		gc.Free = gc.Free[:n-1]
		ok = true
	}
	if !ok {
		return 0, false
	}

	// Count the reuse and color the slot for the current phase.
	if s.Metered {
		gc.Reused++
	}
	gc.Color[id] = reusedColor(gc.phase, int(id), gc.Sweep[0], ColorBlack)
	return id, true
}

// sweepStr sweeps string slot i, freeing white strings and copying survivors out
// of retired shared buffers. Returns the collector work units performed.
func (s *StringTable) sweepStr(i int) int {
	gc := s.Gc.DerefMut()
	switch gc.Color[i] {
	case ColorWhite:
		gc.Color[i] = ColorFree
		work := 1
		if s.Bufs[i].Grow == NoGrow {
			work = FreeWork
		}
		s.release(i)
		gc.Free = append(gc.Free, StrId(i))
		return 1 + work
	case ColorBlack:
		gc.Color[i] = ColorWhite
		g := int(s.Bufs[i].Grow)
		if g >= len(gc.Retired) || !gc.Retired[g] {
			return 1
		}
		s.ownText(i)
		return 1 + FreeWork
	default:
		return 1
	}
}

// startCycle prepares string colors and shared buffer tracking for a new cycle,
// keeping buffers referenced by base strings below base and retiring oversized arenas.
func (s *StringTable) startCycle(base int) {
	// Begin the mark phase and size the color tables for the buffers and grow
	// slots.
	gc := s.Gc.DerefMut()
	gc.phase = PhaseMark
	s.GcLimit = 0
	gc.Color = resizeSlice(gc.Color, len(s.Bufs), ColorWhite)
	gc.GrowLive = resizeSlice(gc.GrowLive[:0], len(s.Grow), false)
	gc.Retired = resizeSlice(gc.Retired, len(s.Grow), false)

	// Mark the grow buffers that the base strings use, and retire the open arena
	// when it is shared.
	limit := min(base, len(s.Bufs))
	for i := 0; i < limit; i++ {
		g := int(s.Bufs[i].Grow)
		if g < len(gc.GrowLive) {
			gc.GrowLive[g] = true
		}
	}
	if s.Arena != NoGrow && int(s.Arena) < len(s.Grow) && len(s.Grow[s.Arena]) >= ArenaRetire {
		gc.Retired[s.Arena] = true
		s.Arena = NoGrow
	}
}

// sweepAtom frees atom a if its backing string remained white. Returns work units done.
func (s *StringTable) sweepAtom(a int) int {
	// Keep the atom when its string is marked, otherwise unregister and free it.
	strID := int(s.AtomStr[a])
	gc := s.Gc.DerefMut()
	if strID >= len(gc.Color) || gc.Color[strID] != ColorWhite {
		return 1
	}
	delete(s.Map, s.Get(StrId(strID)))
	s.AtomStr[a] = StrId(NoAtom)
	s.AtomIndex[a] = math.MaxUint32
	gc.AtomFree = append(gc.AtomFree, Atom(a))
	return 1 + FreeWork
}

// InsertAtomSlow inserts an atom past GcLimit, reusing a freed atom slot when
// available and shading the atom so it survives the active cycle.
func (s *StringTable) InsertAtomSlow(text string, id StrId) Atom {
	// Look up the array index of the text and take a free atom slot when one
	// exists.
	idx := parseArrayIndex(text)
	gc := s.Gc.DerefMut()
	var (
		a  Atom
		ok bool
	)
	if gc.auxTrim != nil && gc.auxTrim.kind == auxAtoms {
		a, ok = gc.auxTrim.atoms.take(&gc.AtomFree, func(i int) bool {
			return i < len(s.AtomStr) && s.AtomStr[i] == StrId(NoAtom)
		})
	} else if n := len(gc.AtomFree); n > 0 {
		a = gc.AtomFree[n-1]
		gc.AtomFree = gc.AtomFree[:n-1]
		ok = true
	}
	if ok {
		s.AtomStr[a] = id
		s.AtomIndex[a] = idx
	} else {
		a = Atom(len(s.AtomStr))
		s.AtomStr = append(s.AtomStr, id)
		s.AtomIndex = append(s.AtomIndex, idx)
	}
	s.Map[text] = a
	if len(s.Map) > s.MapCap {
		s.MapCap = len(s.Map)
	}
	return s.ShadeAtom(a)
}

// FreeAtomSlot appends a freed atom placeholder (used when restoring a saved run).
func (s *StringTable) FreeAtomSlot() {
	// Append an empty atom slot and put it on the free list.
	a := Atom(len(s.AtomStr))
	s.AtomStr = append(s.AtomStr, StrId(NoAtom))
	s.AtomIndex = append(s.AtomIndex, math.MaxUint32)
	gc := s.Gc.DerefMut()
	gc.AtomFree = append(gc.AtomFree, a)
	s.GcLimit = 0
}

// ShadeAtom is the interner write barrier: an atom handed out during an active
// cycle stays alive until both the atom sweep and string sweep have passed it.
func (s *StringTable) ShadeAtom(a Atom) Atom {
	// Return atoms that are out of range.
	if int(a) >= len(s.AtomStr) {
		return a
	}

	// Decide whether the string is still unswept in the current phase.
	id := int(s.AtomStr[a])
	gc := s.Gc.DerefMut()
	var unswept bool
	switch gc.phase {
	case PhaseIdle:
		unswept = false
	case PhaseMark:
		unswept = true
	case PhaseSweep:
		unswept = int(a) >= gc.AtomSweep[0] || id >= gc.Sweep[0]
	}

	// Blacken an unswept white string and keep its grow buffer live.
	if !unswept || id >= len(gc.Color) || gc.Color[id] != ColorWhite {
		return a
	}
	gc.Color[id] = ColorBlack
	g := int(s.Bufs[id].Grow)
	if (g >= len(gc.Retired) || !gc.Retired[g]) && g < len(gc.GrowLive) {
		gc.GrowLive[g] = true
	}
	return a
}

// MarkStr marks string id black during marking (idempotent), keeping its
// non-retired shared buffer live.
func (s *StringTable) MarkStr(id StrId) {
	// Blacken a white string and keep its grow buffer live.
	i := int(id)
	gc := s.Gc.DerefMut()
	if i >= len(gc.Color) || gc.Color[i] != ColorWhite {
		return
	}
	gc.Color[i] = ColorBlack
	g := int(s.Bufs[i].Grow)
	if (g >= len(gc.Retired) || !gc.Retired[g]) && g < len(gc.GrowLive) {
		gc.GrowLive[g] = true
	}
}

// dropDeadGrowInline releases unreferenced shared buffers without starting an AuxTrim.
func (s *StringTable) dropDeadGrowInline() {
	gc := s.Gc.DerefMut()
	arena := int(s.Arena)
	for g := 0; g < len(gc.GrowLive); g++ {
		if gc.GrowLive[g] || g == arena || len(s.Grow[g]) == 0 {
			continue
		}
		s.Grow[g] = ""
		if g < len(gc.Retired) {
			gc.Retired[g] = false
		}
		gc.GrowFree = append(gc.GrowFree, g)
	}
}

// ownText detaches string i from its retired shared buffer into an independent copy.
func (s *StringTable) ownText(i int) {
	b := &s.Bufs[i]
	// Copy bytes into a fresh string so the retired shared buffer can be reclaimed.
	b.Text = strings.Clone(b.Text)
	b.Grow = NoGrow
}

// release clears a freed string slot and returns any attached WTF-16 buffer to WtfFree.
func (s *StringTable) release(i int) {
	if s.Bufs[i].HasWtf {
		w := s.Bufs[i].WtfIdx
		if int(w) < len(s.Wtf) {
			s.Wtf[w] = nil
		}
		gc := s.Gc.DerefMut()
		gc.WtfFree = append(gc.WtfFree, w)
	}
	s.Bufs[i] = emptyStrBuf()
}
