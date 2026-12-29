package compiler

// growSlab carves elements and slices from contiguous blocks whose capacity
// doubles geometrically from an initial minimum up to a maximum chunk size.
// Keeping the cursor as an integer avoids reslicing write barriers on each carve.
type growSlab[T any] struct {
	// buf holds the active slab backing block.
	buf []T
	// next is the index of the next unallocated element in buf.
	next int
}

// alloc carves one slot initialized to v, growing the block geometrically from
// first up to maxChunk.
func (s *growSlab[T]) alloc(first, maxChunk int, v T) *T {
	// Refill the slab with a geometrically larger block when exhausted.
	if s.next >= len(s.buf) {
		size := first
		if len(s.buf) > 0 {
			size = min(maxChunk, max(first, len(s.buf)*2))
		}
		s.buf = make([]T, size)
		s.next = 0
	}
	p := &s.buf[s.next]
	*p = v
	s.next++
	return p
}

// copy copies src into a tight full-capacity subslice carved from the slab.
func (s *growSlab[T]) copy(first, maxChunk int, src []T) []T {
	// Copy empty or oversized slices directly, otherwise carve from the slab.
	n := len(src)
	if n == 0 {
		return nil
	}
	if n > maxChunk/2 {
		out := make([]T, n)
		copy(out, src)
		return out
	}

	// Refill with a geometrically grown block when the remaining tail is too short.
	if len(s.buf)-s.next < n {
		size := min(maxChunk, max(n, first, len(s.buf)*2))
		s.buf = make([]T, size)
		s.next = 0
	}
	out := s.buf[s.next : s.next+n : s.next+n]
	copy(out, src)
	s.next += n
	return out
}

// carveZero returns n zero-initialized elements carved from the slab, or a
// standalone slice when n exceeds half of maxChunk.
func (s *growSlab[T]) carveZero(first, maxChunk, n int) []T {
	// Return nil for empty requests and allocate directly when oversized.
	if n <= 0 {
		return nil
	}
	if n > maxChunk/2 {
		return make([]T, n)
	}

	// Refill with a geometrically grown block when the remaining tail is too short.
	if len(s.buf)-s.next < n {
		size := min(maxChunk, max(n, first, len(s.buf)*2))
		s.buf = make([]T, size)
		s.next = 0
	}
	out := s.buf[s.next : s.next+n : s.next+n]
	s.next += n
	return out
}

// resetSlab clears the used prefix of s so it can be reused across parses, or
// drops the backing slice if it grew past maxCap.
func resetSlab[T any](s *growSlab[T], maxCap int) {
	if len(s.buf) > maxCap {
		*s = growSlab[T]{}
		return
	}
	if s.next > 0 {
		clear(s.buf[:s.next])
		s.next = 0
	}
}
