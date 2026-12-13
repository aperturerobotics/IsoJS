package collector

// startTrim captures the object free list and begins incremental tail chunk
// reclamation and descending free-list rebuilding.
func (r *Runtime) startTrim(postAux bool) {
	old := r.Gc.free
	r.Gc.free = nil
	r.Gc.trim = &trim{
		old:      old,
		front:    0,
		back:     len(old),
		lo:       r.Heap.Len(),
		hi:       r.Heap.Len(),
		scanning: true,
		postAux:  postAux,
		free:     len(old),
	}
}

func (r *Runtime) sparse() bool {
	return r.sparseFor(r.Gc.shrinkMode)
}

func (r *Runtime) sparseFor(mode ShrinkMode) bool {
	// Check whether trailing chunks exceed the shrink mode's headroom budget.
	chunks := r.Heap.ChunkCount()
	base := len(r.Heap.baseSlice())
	live := max(r.Heap.Len()-r.Gc.FreeLen()-base, 0)
	if chunks <= 1 || mode.SparseBudget(live) > (chunks-1)*HeapChunk {
		return false
	}
	floor := max(r.SnapshotBase.Heap, base)
	lastFree := r.Heap.Len() > floor &&
		r.Heap.Len()-1 < len(r.Heap.marks.color) &&
		r.Heap.marks.color[r.Heap.Len()-1] == ColorFree
	ascendingFree := len(r.Gc.free) >= 2 && r.Gc.free[0] < r.Gc.free[len(r.Gc.free)-1]
	return lastFree || ascendingFree
}

// trim runs one budgeted step of incremental heap tail chunk reclamation.
// Returns true once trimming finishes.
func (r *Runtime) trim(work *int, budget int) bool {
	// Stop tail scanning if the heap grew since trim started.
	floor := max(r.SnapshotBase.Heap, len(r.Heap.baseSlice()))
	t := r.Gc.trim
	color := r.Heap.marks.color
	if t.hi != r.Heap.Len() {
		t.scanning = false
	}

	// Scan downward from lo to find the contiguous free tail above floor.
	for t.scanning && *work < budget {
		if t.lo > floor && t.lo-1 < len(color) && color[t.lo-1] == ColorFree {
			t.lo--
			*work++
		} else {
			t.scanning = false
		}
	}

	// Rebuild free list in descending order from old[front:back] so Pop reuses lowest slots first.
	if !t.scanning {
		for t.back > t.front && *work < budget {
			t.back--
			id := t.old[t.back]
			if int(id) < t.lo && int(id) < len(color) && color[id] == ColorFree {
				r.Gc.free = append(r.Gc.free, id)
				*work += MoveWork
			}
			*work++
		}
		if t.back == t.front && cap(t.old) > 0 {
			t.old = nil
		} else if t.back < len(t.old) {
			t.old = t.old[:t.back]
		}
	}

	// Drop at most TrimChunks trailing chunks per step.
	chunks := 0
	for t.hi == r.Heap.Len() && chunks < TrimChunks {
		whole := r.Heap.ChunkCount() > 1 &&
			len(r.Heap.baseSlice())+(r.Heap.ChunkCount()-1)*HeapChunk >= t.lo
		if !whole && (t.scanning || t.back > t.front) {
			break
		}
		gone := r.Heap.dropFreeTail(t.lo)
		if gone == 0 {
			break
		}
		t.hi = r.Heap.Len()
		t.free -= gone
		chunks++
	}

	// Return false when the trim cannot make progress yet.
	if t.scanning || t.back > t.front || (t.hi == r.Heap.Len() && t.lo < t.hi) {
		return false
	}

	// Trim finished: release trim state and shrink color/free slices under 4x hysteresis.
	r.Gc.trim = nil
	vecFloor := r.Gc.shrinkMode.AuxFloor()
	if shouldShrinkVec(len(r.Heap.marks.color), cap(r.Heap.marks.color), vecFloor) {
		target := shrinkVecTarget(len(r.Heap.marks.color), vecFloor)
		next := make([]uint8, len(r.Heap.marks.color), target)
		copy(next, r.Heap.marks.color)
		r.Heap.marks.color = next
	}
	if shouldShrinkVec(len(r.Gc.free), cap(r.Gc.free), vecFloor) {
		target := shrinkVecTarget(len(r.Gc.free), vecFloor)
		next := make([]Id, len(r.Gc.free), target)
		copy(next, r.Gc.free)
		r.Gc.free = next
	}
	return true
}

// needsAuxTrim reports whether Strings, Cells, or heap mark/free slices need
// budgeted post-sweep tail truncation or 4x hysteresis shrinking.
func (r *Runtime) needsAuxTrim() bool {
	// Check grow buffers and their tracking slices first.
	base := r.SnapshotBase
	arenaFloor := r.Gc.shrinkMode.AuxFloor()
	s := r.Strings
	gc := s.Gc.Deref()
	if len(gc.GrowLive) > GrowShrinkFloor ||
		cap(s.Grow) > GrowShrinkFloor ||
		shouldShrinkVec(len(gc.GrowLive), cap(gc.GrowLive), GrowShrinkFloor) ||
		shouldShrinkVec(len(gc.Retired), cap(gc.Retired), GrowShrinkFloor) ||
		shouldShrinkVec(len(gc.GrowFree), cap(gc.GrowFree), GrowShrinkFloor) {
		return true
	}

	// Check string buffers and colors.
	bufsLen := len(s.Bufs)
	liveBufs := max(bufsLen-len(gc.Free), 0)
	if shouldTrimTail(
		cap(s.Bufs), bufsLen, liveBufs, arenaFloor, base.Bufs,
		bufsLen > 0 && bufsLen-1 < len(gc.Color) && gc.Color[bufsLen-1] == ColorFree,
	) ||
		shouldShrinkVec(bufsLen, cap(s.Bufs), arenaFloor) ||
		shouldShrinkVec(len(gc.Color), cap(gc.Color), arenaFloor) ||
		shouldShrinkVec(len(gc.Free), cap(gc.Free), arenaFloor) {
		return true
	}

	// Check atoms and interner map.
	atomsLen := len(s.AtomStr)
	liveAtoms := max(atomsLen-len(gc.AtomFree), 0)
	if shouldTrimTail(
		cap(s.AtomStr), atomsLen, liveAtoms, arenaFloor, base.Atoms,
		atomsLen > 0 && s.AtomStr[atomsLen-1] == StrId(NoAtom),
	) ||
		shouldShrinkVec(atomsLen, cap(s.AtomStr), arenaFloor) ||
		shouldShrinkVec(len(s.AtomIndex), cap(s.AtomIndex), arenaFloor) ||
		shouldShrinkVec(len(gc.AtomFree), cap(gc.AtomFree), arenaFloor) ||
		shouldShrinkMap(len(s.Map), s.MapCap) {
		return true
	}

	// Check WTF-16 side table.
	wtfLen := len(s.Wtf)
	liveWtf := max(wtfLen-len(gc.WtfFree), 0)
	if shouldTrimTail(
		cap(s.Wtf), wtfLen, liveWtf, GrowShrinkFloor, 0,
		wtfLen > 0 && len(s.Wtf[wtfLen-1]) == 0,
	) ||
		shouldShrinkVec(wtfLen, cap(s.Wtf), GrowShrinkFloor) ||
		shouldShrinkVec(len(gc.WtfFree), cap(gc.WtfFree), GrowShrinkFloor) {
		return true
	}

	// Check closure cells and heap mark/free vectors.
	cellsLen := len(r.Cells)
	liveCells := max(cellsLen-len(r.Gc.cellFree), 0)
	return shouldTrimTail(
		cap(r.Cells), cellsLen, liveCells, arenaFloor, base.Cells,
		cellsLen > 0 && cellsLen-1 < len(r.Gc.cellColor) && r.Gc.cellColor[cellsLen-1] == ColorFree,
	) ||
		shouldShrinkVec(cellsLen, cap(r.Cells), arenaFloor) ||
		shouldShrinkVec(len(r.Gc.cellColor), cap(r.Gc.cellColor), arenaFloor) ||
		shouldShrinkVec(len(r.Gc.cellFree), cap(r.Gc.cellFree), arenaFloor) ||
		(r.Gc.trim == nil && (shouldShrinkVec(len(r.Heap.marks.color), cap(r.Heap.marks.color), arenaFloor) ||
			shouldShrinkVec(len(r.Gc.free), cap(r.Gc.free), arenaFloor)))
}

// nextAuxStage selects the next active auxTrim stage starting from stage index
// from (0=Bufs, 1=Atoms, 2=Cells, 3=Wtf, else=Shrink).
func (r *Runtime) nextAuxStage(from uint8) auxTrim {
	// Probe each auxiliary arena in order starting at from.
	base := r.SnapshotBase
	arenaFloor := r.Gc.shrinkMode.AuxFloor()
	s := r.Strings
	gc := s.Gc.DerefMut()

	// Stage 0: string buffers tail trim.
	if from == 0 {
		length := len(s.Bufs)
		live := max(length-len(gc.Free), 0)
		if shouldTrimTail(
			cap(s.Bufs), length, live, arenaFloor, base.Bufs,
			length > 0 && length-1 < len(gc.Color) && gc.Color[length-1] == ColorFree,
		) {
			return auxTrim{kind: auxBufs, bufs: startListTrim(&gc.Free, length)}
		}
	}

	// Stage 1: atoms tail trim.
	if from <= 1 {
		length := len(s.AtomStr)
		live := max(length-len(gc.AtomFree), 0)
		if shouldTrimTail(
			cap(s.AtomStr), length, live, arenaFloor, base.Atoms,
			length > 0 && s.AtomStr[length-1] == StrId(NoAtom),
		) {
			return auxTrim{kind: auxAtoms, atoms: startListTrim(&gc.AtomFree, length)}
		}
	}

	// Stage 2: closure cells tail trim.
	if from <= 2 {
		length := len(r.Cells)
		live := max(length-len(r.Gc.cellFree), 0)
		if shouldTrimTail(
			cap(r.Cells), length, live, arenaFloor, base.Cells,
			length > 0 && length-1 < len(r.Gc.cellColor) && r.Gc.cellColor[length-1] == ColorFree,
		) {
			return auxTrim{kind: auxCells, cells: startListTrim(&r.Gc.cellFree, length)}
		}
	}

	// Stage 3: WTF-16 side table tail trim.
	if from <= 3 {
		length := len(s.Wtf)
		live := max(length-len(gc.WtfFree), 0)
		if shouldTrimTail(
			cap(s.Wtf), length, live, GrowShrinkFloor, 0,
			length > 0 && len(s.Wtf[length-1]) == 0,
		) {
			return auxTrim{kind: auxWtf, wtf: startListTrim(&gc.WtfFree, length)}
		}
	}

	return auxTrim{kind: auxShrink}
}

// auxTrim advances the budgeted post-sweep auxiliary trim state machine.
// Returns true once all stages complete.
func (r *Runtime) auxTrim(work *int, budget int) bool {
	// Fast-path normal cycles below hysteresis floors by dropping dead grow buffers inline.
	strGc := r.Strings.Gc.DerefMut()
	state := strGc.auxTrim
	strGc.auxTrim = nil
	if state == nil {
		if !r.needsAuxTrim() {
			r.Strings.dropDeadGrowInline()
			return true
		}
		live := max(len(r.Strings.Grow)-len(strGc.GrowLive), 0)
		state = &auxTrim{kind: auxDropGrow, dropLive: live}
	}
	if *work >= budget {
		strGc.auxTrim = state
		return false
	}

	// Resume the auxiliary trim and dispatch on the kind of table it is trimming.
	base := r.SnapshotBase
	shrunk := false
	for {
		switch state.kind {
		case auxDropGrow:
			if !r.auxStepDropGrow(state, work, budget) {
				strGc.auxTrim = state
				return false
			}
		case auxGrow:
			if !r.auxStepGrow(state, work, budget) {
				strGc.auxTrim = state
				return false
			}
		case auxBufs:
			if !r.auxStepBufs(state, base.Bufs, work, budget) {
				strGc.auxTrim = state
				return false
			}
		case auxAtoms:
			if !r.auxStepAtoms(state, base.Atoms, work, budget) {
				strGc.auxTrim = state
				return false
			}
		case auxCells:
			if !r.auxStepCells(state, base.Cells, work, budget) {
				strGc.auxTrim = state
				return false
			}
		case auxWtf:
			if !r.auxStepWtf(state, work, budget) {
				strGc.auxTrim = state
				return false
			}
		case auxShrink:
			if !r.auxStepShrink(state, work, budget, &shrunk) {
				strGc.auxTrim = state
				return false
			}
			return true
		}
		if *work >= budget {
			strGc.auxTrim = state
			return false
		}
	}
}

func (r *Runtime) auxStepDropGrow(state *auxTrim, work *int, budget int) bool {
	// Release unreferenced shared string buffers in bounded steps.
	s := r.Strings
	gc := s.Gc.DerefMut()
	arena := int(s.Arena)
	for state.dropAt < len(gc.GrowLive) && *work < budget {
		g := state.dropAt
		state.dropAt++
		if gc.GrowLive[g] || g == arena {
			state.dropLive++
			*work++
		} else if len(s.Grow[g]) == 0 {
			*work++
		} else {
			s.Grow[g] = ""
			if g < len(gc.Retired) {
				gc.Retired[g] = false
			}
			gc.GrowFree = append(gc.GrowFree, g)
			*work += 1 + FreeWork
		}
	}
	if state.dropAt < len(gc.GrowLive) {
		return false
	}

	// Decide whether to trim Grow's free tail or advance to the next stage.
	length := len(s.Grow)
	lastFree := length > 0 &&
		length-1 < len(gc.GrowLive) &&
		!gc.GrowLive[length-1] &&
		length-1 != arena &&
		len(s.Grow[length-1]) == 0
	if shouldTrimTail(cap(s.Grow), length, state.dropLive, GrowShrinkFloor, 0, lastFree) {
		*state = auxTrim{kind: auxGrow, grow: startListTrim(&gc.GrowFree, length)}
	} else {
		*state = r.nextAuxStage(0)
	}
	return true
}

func (r *Runtime) auxStepGrow(state *auxTrim, work *int, budget int) bool {
	// Trim free tail slots from Grow and advance to Bufs.
	s := r.Strings
	gc := s.Gc.DerefMut()
	arena := int(s.Arena)
	done := state.grow.advance(&gc.GrowFree, 0, len(s.Grow), work, budget, func(g int) bool {
		return g < len(gc.GrowLive) && !gc.GrowLive[g] && g != arena && len(s.Grow[g]) == 0
	})
	if !done {
		return false
	}
	if state.grow.hi == len(s.Grow) && state.grow.lo < state.grow.hi {
		gone := state.grow.hi - state.grow.lo
		clear(s.Grow[state.grow.lo:])
		s.Grow = s.Grow[:state.grow.lo]
		if len(gc.GrowLive) > state.grow.lo {
			gc.GrowLive = gc.GrowLive[:state.grow.lo]
		}
		if len(gc.Retired) > state.grow.lo {
			gc.Retired = gc.Retired[:state.grow.lo]
		}
		state.grow.hi = state.grow.lo
		state.grow.free -= gone
	}
	*state = r.nextAuxStage(0)
	return true
}

func (r *Runtime) auxStepBufs(state *auxTrim, floor int, work *int, budget int) bool {
	// Trim free tail slots from Bufs in bounded chunks and advance to Atoms.
	s := r.Strings
	gc := s.Gc.DerefMut()
	done := state.bufs.advance(&gc.Free, floor, len(s.Bufs), work, budget, func(i int) bool {
		return i < len(gc.Color) && gc.Color[i] == ColorFree
	})
	if !done {
		return false
	}
	if state.bufs.hi == len(s.Bufs) && state.bufs.lo < state.bufs.hi {
		n := min(state.bufs.hi-state.bufs.lo, max(budget-*work, 1))
		to := state.bufs.hi - n
		clear(s.Bufs[to:])
		s.Bufs = s.Bufs[:to]
		if len(gc.Color) > to {
			gc.Color = gc.Color[:to]
		}
		state.bufs.hi = to
		state.bufs.free = max(state.bufs.free-n, 0)
		*work += n
		if state.bufs.lo < state.bufs.hi {
			return false
		}
	}
	*state = r.nextAuxStage(1)
	return true
}

func (r *Runtime) auxStepAtoms(state *auxTrim, floor int, work *int, budget int) bool {
	// Trim free tail slots from AtomStr/AtomIndex and advance to Cells.
	s := r.Strings
	gc := s.Gc.DerefMut()
	done := state.atoms.advance(&gc.AtomFree, floor, len(s.AtomStr), work, budget, func(i int) bool {
		return s.AtomStr[i] == StrId(NoAtom)
	})
	if !done {
		return false
	}
	if state.atoms.hi == len(s.AtomStr) && state.atoms.lo < state.atoms.hi {
		gone := state.atoms.hi - state.atoms.lo
		s.AtomStr = s.AtomStr[:state.atoms.lo]
		s.AtomIndex = s.AtomIndex[:state.atoms.lo]
		state.atoms.hi = state.atoms.lo
		state.atoms.free -= gone
	}
	*state = r.nextAuxStage(2)
	return true
}

func (r *Runtime) auxStepCells(state *auxTrim, floor int, work *int, budget int) bool {
	// Trim free tail slots from Cells/cellColor and advance to Wtf.
	done := state.cells.advance(&r.Gc.cellFree, floor, len(r.Cells), work, budget, func(i int) bool {
		return i < len(r.Gc.cellColor) && r.Gc.cellColor[i] == ColorFree
	})
	if !done {
		return false
	}
	if state.cells.hi == len(r.Cells) && state.cells.lo < state.cells.hi {
		gone := state.cells.hi - state.cells.lo
		clear(r.Cells[state.cells.lo:])
		r.Cells = r.Cells[:state.cells.lo]
		if len(r.Gc.cellColor) > state.cells.lo {
			r.Gc.cellColor = r.Gc.cellColor[:state.cells.lo]
		}
		state.cells.hi = state.cells.lo
		state.cells.free -= gone
	}
	*state = r.nextAuxStage(3)
	return true
}

func (r *Runtime) auxStepWtf(state *auxTrim, work *int, budget int) bool {
	// Trim empty tail slots from Wtf and advance to Shrink.
	s := r.Strings
	gc := s.Gc.DerefMut()
	done := state.wtf.advance(&gc.WtfFree, 0, len(s.Wtf), work, budget, func(i int) bool {
		return len(s.Wtf[i]) == 0
	})
	if !done {
		return false
	}
	if state.wtf.hi == len(s.Wtf) && state.wtf.lo < state.wtf.hi {
		n := min(state.wtf.hi-state.wtf.lo, max(budget-*work, 1))
		to := state.wtf.hi - n
		clear(s.Wtf[to:])
		s.Wtf = s.Wtf[:to]
		state.wtf.hi = to
		state.wtf.free = max(state.wtf.free-n, 0)
		*work += n
		if state.wtf.lo < state.wtf.hi {
			return false
		}
	}
	*state = auxTrim{kind: auxShrink}
	return true
}

func (r *Runtime) auxStepShrink(state *auxTrim, work *int, budget int, shrunk *bool) bool {
	// Visit all 18 auxiliary slices/maps under 4x hysteresis, shrinking at most one per step.
	arenaFloor := r.Gc.shrinkMode.AuxFloor()
	s := r.Strings
	gc := s.Gc.DerefMut()
	for state.shrinkAt < AuxShrinkCount {
		var ok bool
		switch state.shrinkAt {
		case 0:
			ok = tryShrinkVec(&s.Bufs, arenaFloor, work, budget, shrunk)
		case 1:
			ok = tryShrinkVec(&gc.Color, arenaFloor, work, budget, shrunk)
		case 2:
			ok = tryShrinkVec(&gc.Free, arenaFloor, work, budget, shrunk)
		case 3:
			ok = tryShrinkVec(&s.AtomStr, arenaFloor, work, budget, shrunk)
		case 4:
			ok = tryShrinkVec(&s.AtomIndex, arenaFloor, work, budget, shrunk)
		case 5:
			ok = tryShrinkVec(&gc.AtomFree, arenaFloor, work, budget, shrunk)
		case 6:
			ok = tryShrinkMap(&s.Map, &s.MapCap, work, budget, shrunk)
		case 7:
			ok = tryShrinkVec(&s.Grow, GrowShrinkFloor, work, budget, shrunk)
		case 8:
			ok = tryShrinkVec(&gc.GrowLive, GrowShrinkFloor, work, budget, shrunk)
		case 9:
			ok = tryShrinkVec(&gc.Retired, GrowShrinkFloor, work, budget, shrunk)
		case 10:
			ok = tryShrinkVec(&gc.GrowFree, GrowShrinkFloor, work, budget, shrunk)
		case 11:
			ok = tryShrinkVec(&s.Wtf, GrowShrinkFloor, work, budget, shrunk)
		case 12:
			ok = tryShrinkVec(&gc.WtfFree, GrowShrinkFloor, work, budget, shrunk)
		case 13:
			ok = tryShrinkVec(&r.Cells, arenaFloor, work, budget, shrunk)
		case 14:
			ok = tryShrinkVec(&r.Gc.cellColor, arenaFloor, work, budget, shrunk)
		case 15:
			ok = tryShrinkVec(&r.Gc.cellFree, arenaFloor, work, budget, shrunk)
		case 16:
			ok = tryShrinkVec(&r.Heap.marks.color, arenaFloor, work, budget, shrunk)
		case 17:
			ok = tryShrinkVec(&r.Gc.free, arenaFloor, work, budget, shrunk)
		default:
			ok = true
		}
		if !ok {
			return false
		}
		state.shrinkAt++
	}
	return true
}

// tryShrinkMap rebuilds *m smaller under 4x hysteresis, at most one shrink per step.
func tryShrinkMap(m *map[string]Atom, trackedCap *int, work *int, budget int, shrunk *bool) bool {
	// Skip when the map does not meet the 4x hysteresis shrink threshold.
	length := len(*m)
	if !shouldShrinkMap(length, *trackedCap) {
		return true
	}
	if *shrunk || (*work > 0 && *work+length >= budget) {
		return false
	}

	// Rebuild the map with the smaller target capacity.
	target := shrinkMapTarget(length)
	next := make(map[string]Atom, target)
	for k, v := range *m {
		next[k] = v
	}
	*m = next
	*trackedCap = target
	*work += max(length, 1)
	*shrunk = true
	return true
}
