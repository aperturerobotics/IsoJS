package vm

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"unsafe"
)

// snapStrings is the string table of a snapshot. It keeps the sharing the
// table has in memory, so a snapshot is linear in the text the VM holds: a
// loop of s += x leaves one string per step, and writing each out whole would
// store every prefix and grow with the square of the result.
type snapStrings struct {
	// Chunks holds each run of text once, however many strings overlap it.
	Chunks []string
	// Chunk is, for each StrID, one more than the index in Chunks of the run
	// its text lies in, or 0 for an empty string or a rope.
	Chunk []uint
	// Off is the byte offset of each string's text in its chunk.
	Off []uint
	// Len is the byte length of each string's text.
	Len []uint
	// Ropes lists the strings that are ropes, by ascending ID. A restore works
	// out each one's lengths from its halves.
	Ropes []snapRope
}

// snapRope is one rope node.
type snapRope struct {
	// ID is the rope's own StrID.
	ID StrID
	// Left is StrEntry.Left.
	Left StrID
	// Right is StrEntry.Right.
	Right StrID
	// Measured reports that the rope's UTF-16 length was known, so reading it
	// flattens the rope in neither the saved nor the restored VM.
	Measured bool
}

// textSpan is where one flat string's text lies in memory. No string moves
// while the table refers to it, so addresses compare for the whole save.
type textSpan struct {
	// id is the string.
	id StrID
	// start and end bound its bytes.
	start, end uintptr
}

// encodeSnapStrings copies the entries of st that keep reports true for,
// without flattening a rope or changing st. The others keep their StrIDs and
// become empty strings. Strings whose texts overlap in memory lie in one
// allocation and share a chunk; texts that only touch stay apart. It sorts the
// flat strings, and reads no text.
func encodeSnapStrings(st *Strings, keep func(StrID) bool) snapStrings {
	// Record the kept ropes, and the span of every kept flat text.
	n := st.Len()
	out := snapStrings{Chunk: make([]uint, n), Off: make([]uint, n), Len: make([]uint, n)}
	spans := make([]textSpan, 0, n)
	for i := range n {
		if !keep(StrID(i)) {
			continue
		}
		e := st.bufs.At(i)
		if e.IsRope {
			out.Ropes = append(out.Ropes, snapRope{ID: StrID(i), Left: e.Left, Right: e.Right, Measured: e.units != 0})
			continue
		}
		if e.Text != "" {
			start := uintptr(unsafe.Pointer(unsafe.StringData(e.Text)))
			spans = append(spans, textSpan{StrID(i), start, start + uintptr(len(e.Text))})
		}
	}
	slices.SortFunc(spans, func(a, b textSpan) int {
		return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(a.id, b.id))
	})

	// Each run of overlapping spans is one chunk, starting at its first.
	for len(spans) > 0 {
		first, end, k := spans[0], spans[0].end, 1
		for k < len(spans) && spans[k].start < end {
			end = max(end, spans[k].end)
			k++
		}
		data := unsafe.StringData(st.bufs.At(int(first.id)).Text)
		out.Chunks = append(out.Chunks, unsafe.String(data, int(end-first.start)))
		for _, sp := range spans[:k] {
			out.Chunk[sp.id] = uint(len(out.Chunks))
			out.Off[sp.id] = uint(sp.start - first.start)
			out.Len[sp.id] = uint(sp.end - sp.start)
		}
		spans = spans[k:]
	}
	return out
}

// decode appends the saved strings to the empty table st, each at its old
// StrID and sharing its chunk's text. It fails on a table whose references
// fall outside it, and on a rope that contains itself or is longer than
// MaxStringLen.
func (s *snapStrings) decode(st *Strings) error {
	// Require one offset and length per string.
	n := len(s.Chunk)
	if len(s.Off) != n || len(s.Len) != n {
		return errors.New("invalid isojs snapshot: string table lengths differ")
	}

	// Push every entry in order, taking the ropes as their IDs come up.
	ropes := s.Ropes
	for i := range n {
		if len(ropes) > 0 && int(ropes[0].ID) == i {
			r := ropes[0]
			ropes = ropes[1:]
			if uint(r.Left) >= uint(n) || uint(r.Right) >= uint(n) {
				return errors.New("invalid isojs snapshot: rope " + strconv.Itoa(i) + " is out of range")
			}
			// Units of one marks the rope for measureRopes to measure.
			var units uint32
			if r.Measured {
				units = 1
			}
			st.pushRope(r.Left, r.Right, 0, false, units)
			continue
		}
		if s.Chunk[i] == 0 {
			st.pushLeaf("", false, 0)
			continue
		}
		if s.Chunk[i] > uint(len(s.Chunks)) {
			return errors.New("invalid isojs snapshot: string " + strconv.Itoa(i) + " has no chunk")
		}
		chunk := s.Chunks[s.Chunk[i]-1]
		off, size := s.Off[i], s.Len[i]
		if off > uint(len(chunk)) || size > uint(len(chunk))-off {
			return errors.New("invalid isojs snapshot: string " + strconv.Itoa(i) + " is out of range")
		}
		st.pushLeaf(chunk[off:off+size], false, 0)
	}
	if len(ropes) > 0 {
		return errors.New("invalid isojs snapshot: rope " + strconv.FormatUint(uint64(ropes[0].ID), 10) + " is out of order")
	}
	return s.measureRopes(st)
}

// measureRopes sets the byte length of every rope decode pushed to st, and the
// UTF-16 length and ASCII flag of each one that had them, in time linear in the
// ropes and the text of the flat strings they join. It measures halves first
// whatever order their IDs are in, since a rope that took a swept slot can have
// halves with higher IDs.
func (s *snapStrings) measureRopes(st *Strings) error {
	// A table of leaves has nothing to measure.
	if len(s.Ropes) == 0 {
		return nil
	}

	// open has a bit for each string and marks a rope whose halves are being
	// measured, so meeting an open one again means it contains itself.
	var openBuf [4]uint64
	words := (st.Len() + 63) / 64
	open := openBuf[:0]
	if words <= len(openBuf) {
		open = openBuf[:words]
	} else {
		open = make([]uint64, words)
	}

	// Walk down from each rope with an explicit stack, since a chain can hold
	// as many ropes as the table.
	var stackBuf [16]StrID
	stack := stackBuf[:0]
	for _, r := range s.Ropes {
		stack = append(stack, r.ID)
		for len(stack) > 0 {
			// A measured rope has a length, since no rope is empty.
			id := stack[len(stack)-1]
			e := st.bufs.At(int(id))
			if e.ByteLen > 0 {
				stack = stack[:len(stack)-1]
				continue
			}

			// Measure the unmeasured halves first.
			open[id>>6] |= 1 << (id & 63)
			waits := false
			for _, half := range [...]StrID{e.Left, e.Right} {
				h := st.bufs.At(int(half))
				if !h.IsRope || h.ByteLen > 0 {
					continue
				}
				if open[half>>6]&(1<<(half&63)) != 0 {
					return errors.New("invalid isojs snapshot: rope " + strconv.FormatUint(uint64(half), 10) + " contains itself")
				}
				stack = append(stack, half)
				waits = true
			}
			if waits {
				continue
			}

			// Both halves are measured, and neither is over the limit.
			l, r := st.bufs.At(int(e.Left)), st.bufs.At(int(e.Right))
			size := entryLen(l) + entryLen(r)
			if size == 0 || size > MaxStringLen {
				return errors.New("invalid isojs snapshot: rope " + strconv.FormatUint(uint64(id), 10) + " is " + strconv.FormatUint(uint64(size), 10) + " bytes long")
			}
			e.ByteLen = size

			// Add the halves' UTF-16 lengths, as ConcatPair does.
			if e.units != 0 {
				ul, okl := measured(l)
				ur, okr := measured(r)
				e.units, e.ascii = 0, false
				if okl && okr {
					e.units, e.ascii = ul+ur+1, l.ascii && r.ascii
				}
			}
			open[id>>6] &^= 1 << (id & 63)
			stack = stack[:len(stack)-1]
		}
	}
	return nil
}
