package vm

import (
	"cmp"
	"errors"
	"math"
	"slices"
	"strconv"
	"unsafe"
)

// snapStrings is the string table of a snapshot. It keeps the sharing the
// table has in memory, so a snapshot is linear in the text the VM holds: a
// loop of s += x leaves one string per step, and writing each out whole would
// store every prefix and grow with the square of the result.
type snapStrings struct {
	// Slots is the length of the table, up to its last kept string. The slots
	// that neither IDs nor Ropes names are free.
	Slots uint
	// Chunks holds each run of text once, however many strings overlap it.
	Chunks []string
	// IDs lists the kept strings that are flat, ascending.
	IDs []StrID
	// Chunk is, for each of IDs, one more than the index in Chunks of the run
	// its text lies in, or 0 for an empty string.
	Chunk []uint
	// Off is the byte offset of the text of each of IDs in its chunk.
	Off []uint
	// Len is the byte length of the text of each of IDs.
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
	// at is the string's index in snapStrings.IDs.
	at int
	// start and end bound its bytes.
	start, end uintptr
}

// encodeSnapStrings copies the entries of st that keep reports true for,
// without flattening a rope or changing st. The kept strings keep their
// StrIDs and the slots of the others become free, so the result's size
// depends on what is kept and not on how many strings the VM ever made.
// Strings whose texts overlap in memory lie in one allocation and share a
// chunk; texts that only touch stay apart. It visits each slot once, sorts
// the kept flat strings, and reads no text.
func encodeSnapStrings(st *Strings, keep func(StrID) bool) snapStrings {
	// Record the kept ropes, and the span of every kept flat text.
	var out snapStrings
	var spans []textSpan
	for i := range st.Len() {
		if !keep(StrID(i)) {
			continue
		}
		out.Slots = uint(i) + 1
		e := st.bufs.At(i)
		if e.IsRope {
			out.Ropes = append(out.Ropes, snapRope{ID: StrID(i), Left: e.Left, Right: e.Right, Measured: e.units != 0})
			continue
		}
		if e.Text != "" {
			start := uintptr(unsafe.Pointer(unsafe.StringData(e.Text)))
			spans = append(spans, textSpan{len(out.IDs), start, start + uintptr(len(e.Text))})
		}
		out.IDs = append(out.IDs, StrID(i))
	}
	n := len(out.IDs)
	out.Chunk, out.Off, out.Len = make([]uint, n), make([]uint, n), make([]uint, n)
	slices.SortFunc(spans, func(a, b textSpan) int {
		return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(a.at, b.at))
	})

	// Each run of overlapping spans is one chunk, starting at its first.
	for len(spans) > 0 {
		first, end, k := spans[0], spans[0].end, 1
		for k < len(spans) && spans[k].start < end {
			end = max(end, spans[k].end)
			k++
		}
		data := unsafe.StringData(st.bufs.At(int(out.IDs[first.at])).Text)
		out.Chunks = append(out.Chunks, unsafe.String(data, int(end-first.start)))
		for _, sp := range spans[:k] {
			out.Chunk[sp.at] = uint(len(out.Chunks))
			out.Off[sp.at] = uint(sp.start - first.start)
			out.Len[sp.at] = uint(sp.end - sp.start)
		}
		spans = spans[k:]
	}
	return out
}

// decode fills the empty table st with the saved strings, each at its old
// StrID and sharing its chunk's text. Every chunkLen slots that hold no string
// share one empty chunk, and the other free slots go on st's free list, so st
// takes memory for the strings it holds. It fails on a table whose references
// fall outside it, and on a rope that contains itself or is longer than
// MaxStringLen.
func (s *snapStrings) decode(st *Strings) error {
	// Require one chunk, offset and length per flat string.
	if len(s.Chunk) != len(s.IDs) || len(s.Off) != len(s.IDs) || len(s.Len) != len(s.IDs) {
		return errors.New("invalid isojs snapshot: string table lengths differ")
	}
	if s.Slots > math.MaxInt32 {
		return errors.New("invalid isojs snapshot: string table has " + strconv.FormatUint(uint64(s.Slots), 10) + " slots")
	}

	// Set a bit for every string, requiring each list to ascend and no
	// string to be in both, so the bits count the strings.
	n := int(s.Slots)
	used := make([]uint64, (n+63)/64)
	mark := func(id StrID, last int) error {
		if int(id) <= last || int(id) >= n || used[id>>6]&(1<<(id&63)) != 0 {
			return errors.New("invalid isojs snapshot: string " + strconv.FormatUint(uint64(id), 10) + " is out of order or range")
		}
		used[id>>6] |= 1 << (id & 63)
		return nil
	}
	last := -1
	for _, id := range s.IDs {
		if err := mark(id, last); err != nil {
			return err
		}
		last = int(id)
	}
	last = -1
	for _, r := range s.Ropes {
		if err := mark(r.ID, last); err != nil {
			return err
		}
		last = int(r.ID)
	}
	st.openSlots(n, used)

	// Fill the flat strings, then the ropes.
	for i, id := range s.IDs {
		if s.Chunk[i] == 0 {
			continue
		}
		if s.Chunk[i] > uint(len(s.Chunks)) {
			return errors.New("invalid isojs snapshot: string " + strconv.FormatUint(uint64(id), 10) + " has no chunk")
		}
		chunk := s.Chunks[s.Chunk[i]-1]
		off, size := s.Off[i], s.Len[i]
		if off > uint(len(chunk)) || size > uint(len(chunk))-off {
			return errors.New("invalid isojs snapshot: string " + strconv.FormatUint(uint64(id), 10) + " is out of range")
		}
		e := st.bufs.At(int(id))
		e.Text, e.ByteLen = chunk[off:off+size], int(size)
	}
	for _, r := range s.Ropes {
		if uint(r.Left) >= uint(n) || uint(r.Right) >= uint(n) {
			return errors.New("invalid isojs snapshot: rope " + strconv.FormatUint(uint64(r.ID), 10) + " is out of range")
		}
		e := st.bufs.At(int(r.ID))
		e.IsRope, e.Left, e.Right = true, r.Left, r.Right
		// Units of one marks the rope for measureRopes to measure.
		if r.Measured {
			e.units = 1
		}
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
