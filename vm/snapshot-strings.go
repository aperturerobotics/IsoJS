package vm

import (
	"cmp"
	"fmt"
	"slices"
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
	// Ropes lists the strings that are ropes, by ascending ID.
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
	// ByteLen is StrEntry.ByteLen.
	ByteLen int
	// ASCII is StrEntry.ascii.
	ASCII bool
	// Units is StrEntry.units.
	Units uint32
}

// textSpan is where one flat string's text lies in memory. No string moves
// while the table refers to it, so addresses compare for the whole save.
type textSpan struct {
	// id is the string.
	id StrID
	// start and end bound its bytes.
	start, end uintptr
}

// encodeSnapStrings copies st's entries without flattening a rope or changing
// st. Strings whose texts overlap in memory lie in one allocation and share a
// chunk; texts that only touch stay apart. It sorts the flat strings, and
// reads no text.
func encodeSnapStrings(st *Strings) snapStrings {
	// Record the ropes, and the span of every flat text.
	n := st.Len()
	out := snapStrings{Chunk: make([]uint, n), Off: make([]uint, n), Len: make([]uint, n)}
	spans := make([]textSpan, 0, n)
	for i := range n {
		e := st.bufs.At(i)
		if e.IsRope {
			out.Ropes = append(out.Ropes, snapRope{
				ID: StrID(i), Left: e.Left, Right: e.Right,
				ByteLen: e.ByteLen, ASCII: e.ascii, Units: e.units,
			})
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
// fall outside it.
func (s *snapStrings) decode(st *Strings) error {
	// Require one offset and length per string.
	n := len(s.Chunk)
	if len(s.Off) != n || len(s.Len) != n {
		return fmt.Errorf("invalid isojs snapshot: string table lengths differ")
	}

	// Push every entry in order, taking the ropes as their IDs come up.
	ropes := s.Ropes
	for i := range n {
		if len(ropes) > 0 && int(ropes[0].ID) == i {
			r := ropes[0]
			ropes = ropes[1:]
			if int(r.Left) >= n || int(r.Right) >= n || r.ByteLen < 0 {
				return fmt.Errorf("invalid isojs snapshot: rope %d is out of range", i)
			}
			st.pushRope(r.Left, r.Right, r.ByteLen, r.ASCII, r.Units)
			continue
		}
		if s.Chunk[i] == 0 {
			st.pushLeaf("", false, 0)
			continue
		}
		if s.Chunk[i] > uint(len(s.Chunks)) {
			return fmt.Errorf("invalid isojs snapshot: string %d has no chunk", i)
		}
		chunk := s.Chunks[s.Chunk[i]-1]
		off, size := s.Off[i], s.Len[i]
		if off > uint(len(chunk)) || size > uint(len(chunk))-off {
			return fmt.Errorf("invalid isojs snapshot: string %d is out of range", i)
		}
		st.pushLeaf(chunk[off:off+size], false, 0)
	}
	if len(ropes) > 0 {
		return fmt.Errorf("invalid isojs snapshot: rope %d is out of order", ropes[0].ID)
	}
	return nil
}
