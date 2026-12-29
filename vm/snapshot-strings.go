package vm

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"
)

// maxSnapStringSlots bounds the string table length a snapshot may request,
// preventing a small corrupt file from allocating gigabytes of slot bitsets.
const maxSnapStringSlots = DefaultMaxStrings

// chunkMeasureState tracks how a chunk has been prepared for UTF-16 length queries.
type chunkMeasureState uint8

const (
	// chunkMeasureRaw scans small non-overlapping slices directly until their
	// cumulative length would exceed the chunk itself.
	chunkMeasureRaw chunkMeasureState = iota
	// chunkMeasureASCII marks a chunk whose bytes are all ASCII, so every slice
	// has UTF-16 length equal to its byte length.
	chunkMeasureASCII
	// chunkMeasureIndexed marks a non-ASCII chunk with a precomputed UTF-16
	// unit prefix sum table.
	chunkMeasureIndexed
)

// chunkMeasure holds the lazy per-chunk UTF-16 measurement cache used by measureRopes.
type chunkMeasure struct {
	// state is the measurement mode for this chunk.
	state chunkMeasureState
	// hasMark reports whether the chunk contains any U+10FFFF surrogate mark.
	hasMark bool
	// scanned counts the bytes scanned directly in chunkMeasureRaw mode.
	scanned uint64
	// prefix holds cumulative UTF-16 unit counts plus one at token boundaries.
	prefix []uint32
}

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
		if e.isRope() {
			out.Ropes = append(out.Ropes, snapRope{ID: StrID(i), Left: e.Left, Right: e.Right, Measured: e.units() != 0})
			continue
		}
		if e.Text != "" {
			start := uintptr(unsafe.Pointer(unsafe.StringData(e.Text)))
			spans = append(spans, textSpan{len(out.IDs), start, start + uintptr(len(e.Text))})
		}
		out.IDs = append(out.IDs, StrID(i))
	}

	// Sort flat text spans by start address so overlapping texts merge into one chunk.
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
	// Require one chunk, offset, and length per flat string, within slot bounds.
	if len(s.Chunk) != len(s.IDs) || len(s.Off) != len(s.IDs) || len(s.Len) != len(s.IDs) {
		return fmt.Errorf("%w: string table lengths differ", ErrSnapshotCorrupt)
	}
	if uint64(s.Slots) > maxSnapStringSlots {
		return fmt.Errorf("%w: string table has %d slots", ErrSnapshotCorrupt, s.Slots)
	}

	// Set a bit for every string, requiring each list to ascend and no string to
	// appear in both, so the bits identify every live slot.
	n := int(s.Slots)
	used := make([]uint64, (n+63)/64)
	mark := func(id StrID, last int) error {
		if uint64(id) >= uint64(n) || int(id) <= last || used[id>>6]&(1<<(id&63)) != 0 {
			return fmt.Errorf("%w: string %d is out of order or range", ErrSnapshotCorrupt, id)
		}
		used[id>>6] |= 1 << (id & 63)
		return nil
	}
	if err := markFlatAndRopeSlots(s.IDs, s.Ropes, mark); err != nil {
		return err
	}
	st.openSlots(n, used)

	// Fill the flat strings with overflow-safe chunk bounds checks.
	for i, id := range s.IDs {
		if s.Chunk[i] == 0 {
			if s.Off[i] != 0 || s.Len[i] != 0 {
				return fmt.Errorf("%w: empty string %d has non-zero span", ErrSnapshotCorrupt, id)
			}
			continue
		}
		if uint64(s.Chunk[i]) > uint64(len(s.Chunks)) {
			return fmt.Errorf("%w: string %d has no chunk", ErrSnapshotCorrupt, id)
		}
		chunk := s.Chunks[s.Chunk[i]-1]
		off, size := uint64(s.Off[i]), uint64(s.Len[i])
		if off > uint64(len(chunk)) || size > uint64(len(chunk))-off || size > MaxStringLen {
			return fmt.Errorf("%w: string %d is out of range", ErrSnapshotCorrupt, id)
		}
		e := st.bufs.At(int(id))
		e.Text, e.ByteLen = chunk[off:off+size], uint32(size)
	}

	// Fill the ropes, requiring both halves to reference live slots.
	for _, r := range s.Ropes {
		if uint64(r.Left) >= uint64(n) || uint64(r.Right) >= uint64(n) {
			return fmt.Errorf("%w: rope %d is out of range", ErrSnapshotCorrupt, r.ID)
		}
		if used[r.Left>>6]&(1<<(r.Left&63)) == 0 || used[r.Right>>6]&(1<<(r.Right&63)) == 0 {
			return fmt.Errorf("%w: rope %d references an empty slot", ErrSnapshotCorrupt, r.ID)
		}
		e := st.bufs.At(int(r.ID))
		e.Left, e.Right = r.Left, r.Right
		u := uint32(0)
		if r.Measured {
			u = 1
		}
		e.meta = packStrMeta(true, false, u)
	}
	return s.measureRopes(st)
}

// markFlatAndRopeSlots validates that flat IDs and rope IDs strictly ascend
// without colliding.
func markFlatAndRopeSlots(ids []StrID, ropes []snapRope, mark func(StrID, int) error) error {
	// Mark ascending flat string IDs first.
	last := -1
	for _, id := range ids {
		if err := mark(id, last); err != nil {
			return err
		}
		last = int(id)
	}

	// Mark ascending rope IDs second.
	last = -1
	for _, r := range ropes {
		if err := mark(r.ID, last); err != nil {
			return err
		}
		last = int(r.ID)
	}
	return nil
}

// measureRopes sets the byte length of every rope decode pushed to st, and the
// UTF-16 length and ASCII flag of each one that had them. Each rope is visited
// once and each shared chunk is scanned at most once to build a UTF-16 prefix
// table when overlapping flat slices exceed its length, so total work is linear
// in the ropes, the flat strings they reference, and the unique chunk bytes.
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

	// Prepare the lazy per-chunk measurement cache and DFS stack.
	var chunks []chunkMeasure
	var stackBuf [16]StrID
	stack := stackBuf[:0]

	// Walk down from each rope with an explicit stack, since a chain can hold
	// as many ropes as the table.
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

			// Measure unmeasured child ropes before combining lengths.
			open[id>>6] |= 1 << (id & 63)
			waits := false
			for _, half := range [...]StrID{e.Left, e.Right} {
				h := st.bufs.At(int(half))
				if !h.isRope() || h.ByteLen > 0 {
					continue
				}
				if open[half>>6]&(1<<(half&63)) != 0 {
					return fmt.Errorf("%w: rope %d contains itself", ErrSnapshotCorrupt, half)
				}
				stack = append(stack, half)
				waits = true
			}
			if waits {
				continue
			}

			// Combine the measured halves with overflow-safe length bounds.
			l, rEntry := st.bufs.At(int(e.Left)), st.bufs.At(int(e.Right))
			size := uint64(entryLen(l)) + uint64(entryLen(rEntry))
			if size == 0 || size > MaxStringLen {
				return fmt.Errorf("%w: rope %d is %d bytes long", ErrSnapshotCorrupt, id, size)
			}
			e.ByteLen = uint32(size)

			// Add the halves UTF-16 lengths when this rope was measured.
			if e.units() != 0 {
				if chunks == nil {
					chunks = make([]chunkMeasure, len(s.Chunks))
				}
				ul, okl := measureEntryCached(s, st, chunks, e.Left)
				ur, okr := measureEntryCached(s, st, chunks, e.Right)
				if okl && okr {
					e.setUnits(ul+ur+1, l.isASCII() && rEntry.isASCII())
				} else {
					e.setUnits(0, false)
				}
			}
			open[id>>6] &^= 1 << (id & 63)
			stack = stack[:len(stack)-1]
		}
	}
	return nil
}

// measureEntryCached returns the UTF-16 unit length of string id, memoizing
// flat entries in StrEntry.units and promoting heavily shared chunks to an O(1)
// lookup so overlapping substrings never rescan a chunk quadratically.
func measureEntryCached(s *snapStrings, st *Strings, chunks []chunkMeasure, id StrID) (uint32, bool) {
	// Return memoized results immediately, and leave unmeasured ropes unmeasured.
	e := st.bufs.At(int(id))
	if u := e.units(); u != 0 {
		return u - 1, true
	}
	if e.isRope() {
		return 0, false
	}

	// Locate the flat string's chunk span using binary search on ascending IDs.
	idx, ok := slices.BinarySearch(s.IDs, id)
	if !ok || s.Chunk[idx] == 0 {
		e.setUnits(1, true)
		return 0, true
	}
	cIdx := s.Chunk[idx] - 1
	chunk := s.Chunks[cIdx]
	off, size := int(s.Off[idx]), int(s.Len[idx])
	ci := &chunks[cIdx]

	// Scan small non-overlapping slices directly; promote the chunk once total
	// scanned bytes would exceed the chunk length.
	if ci.state == chunkMeasureRaw {
		if ci.scanned+uint64(size) <= uint64(len(chunk)) {
			n := UnitLen(e.Text)
			e.setUnits(uint32(n)+1, n == len(e.Text))
			ci.scanned += uint64(size)
			return uint32(n), true
		}
		if asciiPrefix(chunk) == len(chunk) {
			ci.state = chunkMeasureASCII
		} else {
			ci.state = chunkMeasureIndexed
			ci.hasMark = HasMark(chunk)
			ci.prefix = buildUnitPrefix(chunk, ci.hasMark)
		}
	}

	// Answer ASCII chunks and indexed chunks in O(1).
	if ci.state == chunkMeasureASCII {
		e.setUnits(uint32(size)+1, true)
		return uint32(size), true
	}
	n := sliceUnitLen(chunk, ci.prefix, ci.hasMark, off, off+size)
	e.setUnits(uint32(n)+1, n == size)
	return uint32(n), true
}

// buildUnitPrefix computes cumulative UTF-16 code unit counts at every decoded
// token boundary of chunk in one linear pass. Each boundary byte offset stores
// units+1; interior byte offsets remain zero.
func buildUnitPrefix(chunk string, hasMark bool) []uint32 {
	// Allocate one slot per byte boundary plus the end sentinel.
	prefix := make([]uint32, len(chunk)+1)
	var units uint32
	if !hasMark {
		for i := 0; i < len(chunk); {
			prefix[i] = units + 1
			r, sz := utf8.DecodeRuneInString(chunk[i:])
			units += uint32(utf16.RuneLen(r))
			i += sz
		}
		prefix[len(chunk)] = units + 1
		return prefix
	}

	// Decode lone-surrogate marks with the same token boundaries as UnitsOf.
	for i := 0; i < len(chunk); {
		prefix[i] = units + 1
		r, sz := utf8.DecodeRuneInString(chunk[i:])
		i += sz
		if r == LoneSurrogateMark && i < len(chunk) {
			next, nsz := utf8.DecodeRuneInString(chunk[i:])
			if next == LoneSurrogateMark {
				i += nsz
				units += uint32(utf16.RuneLen(LoneSurrogateMark))
				continue
			}
			if next >= 0xE000 && next <= 0xE7FF {
				i += nsz
				units++
				continue
			}
		}
		units += uint32(utf16.RuneLen(r))
	}
	prefix[len(chunk)] = units + 1
	return prefix
}

// sliceUnitLen returns UnitLen(chunk[start:end]) in O(1) using prefix, falling
// back to bounded head and tail scans when a corrupt slice splits a token.
func sliceUnitLen(chunk string, prefix []uint32, hasMark bool, start, end int) int {
	// Valid JavaScript slices always start and end on token boundaries.
	if prefix[start] != 0 && prefix[end] != 0 {
		return int(prefix[end] - prefix[start])
	}

	// Advance past a partial leading token to the next boundary.
	a := start
	for a < end && prefix[a] == 0 {
		a++
	}
	if hasMark && a < end && strings.HasSuffix(chunk[start:a], string(LoneSurrogateMark)) {
		a++
		for a < end && prefix[a] == 0 {
			a++
		}
	}

	// Step back from a partial trailing token and combine the three spans.
	b := end
	for b > a && prefix[b] == 0 {
		b--
	}
	if a >= b {
		return UnitLen(chunk[start:end])
	}
	return UnitLen(chunk[start:a]) + int(prefix[b]-prefix[a]) + UnitLen(chunk[b:end])
}
