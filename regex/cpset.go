package regex

// cpset.go ports regress's CodePointSet: a set of code points held as sorted,
// disjoint, non-adjacent closed intervals.

// codePointMax is the largest code point.
const codePointMax = 0x10FFFF

// interval is the closed range of code points first through last.
type interval struct {
	first, last uint32
}

// cpSet is a set of code points as sorted, disjoint, non-adjacent intervals.
type cpSet struct {
	ivs []interval
}

// cpSetFromPairs builds a set from first, last pairs sorted and disjoint, as
// the generated tables hold them.
func cpSetFromPairs(pairs []uint32) cpSet {
	n := len(pairs) / 2
	if n == 0 {
		return cpSet{}
	}
	ivs := make([]interval, 0, n)
	for i := 0; i+1 < len(pairs); i += 2 {
		iv := interval{pairs[i], pairs[i+1]}
		if k := len(ivs); k > 0 && iv.first <= ivs[k-1].last+1 {
			if iv.first < ivs[k-1].first {
				s := cpSet{ivs: ivs}
				s.add(iv)
				ivs = s.ivs
				continue
			}
			if iv.last > ivs[k-1].last {
				ivs[k-1].last = iv.last
			}
			continue
		}
		ivs = append(ivs, iv)
	}
	return cpSet{ivs: ivs}
}

// clone returns an independent copy of s.
func (s cpSet) clone() cpSet {
	return cpSet{ivs: append([]interval(nil), s.ivs...)}
}

// empty reports whether s holds no code point.
func (s cpSet) empty() bool { return len(s.ivs) == 0 }

// contains reports whether s holds cp.
func (s cpSet) contains(cp uint32) bool {
	lo, hi := 0, len(s.ivs)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if s.ivs[mid].last < cp {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo < len(s.ivs) && s.ivs[lo].first <= cp
}

// add inserts every code point of iv, merging overlapping and adjacent
// intervals.
func (s *cpSet) add(iv interval) {
	// Fast path for appending at the end in sorted order.
	if n := len(s.ivs); n == 0 || iv.first > s.ivs[n-1].last+1 {
		s.ivs = append(s.ivs, iv)
		return
	} else if iv.first >= s.ivs[n-1].first {
		if iv.last > s.ivs[n-1].last {
			s.ivs[n-1].last = iv.last
		}
		return
	}

	// Find the intervals iv overlaps or touches.
	lo, hi := 0, len(s.ivs)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if s.ivs[mid].last+1 < iv.first {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	hi = lo
	for hi < len(s.ivs) && s.ivs[hi].first <= iv.last+1 {
		iv.first = min(iv.first, s.ivs[hi].first)
		iv.last = max(iv.last, s.ivs[hi].last)
		hi++
	}

	// Replace them with the merged interval.
	if lo == hi {
		s.ivs = append(s.ivs, interval{})
		copy(s.ivs[lo+1:], s.ivs[lo:])
		s.ivs[lo] = iv
		return
	}
	s.ivs[lo] = iv
	s.ivs = append(s.ivs[:lo+1], s.ivs[hi:]...)
}

// addOne inserts cp.
func (s *cpSet) addOne(cp uint32) { s.add(interval{cp, cp}) }

// addSet inserts every code point of o.
func (s *cpSet) addSet(o cpSet) {
	for _, iv := range o.ivs {
		s.add(iv)
	}
}

// inverted returns the code points s lacks.
func (s cpSet) inverted() cpSet {
	// Collect the gaps between the intervals.
	out := cpSet{ivs: make([]interval, 0, len(s.ivs)+1)}
	next := uint32(0)
	for _, iv := range s.ivs {
		if iv.first > next {
			out.ivs = append(out.ivs, interval{next, iv.first - 1})
		}
		next = iv.last + 1
	}
	if next <= codePointMax {
		out.ivs = append(out.ivs, interval{next, codePointMax})
	}
	return out
}

// intersect keeps only the code points s shares with o.
func (s *cpSet) intersect(o cpSet) {
	if len(s.ivs) == 0 || len(o.ivs) == 0 {
		s.ivs = nil
		return
	}
	var out []interval
	i, j := 0, 0
	for i < len(s.ivs) && j < len(o.ivs) {
		a, b := s.ivs[i], o.ivs[j]
		first, last := max(a.first, b.first), min(a.last, b.last)
		if first <= last {
			out = append(out, interval{first, last})
		}
		if a.last < b.last {
			i++
		} else {
			j++
		}
	}
	s.ivs = out
}

// remove drops every code point of o.
func (s *cpSet) remove(o cpSet) {
	if len(s.ivs) == 0 || len(o.ivs) == 0 {
		return
	}
	out := make([]interval, 0, len(s.ivs))
	j := 0
	for _, a := range s.ivs {
		cur := a.first
		for j < len(o.ivs) && o.ivs[j].last < cur {
			j++
		}
		for j < len(o.ivs) && o.ivs[j].first <= a.last {
			if o.ivs[j].first > cur {
				out = append(out, interval{cur, o.ivs[j].first - 1})
			}
			if o.ivs[j].last >= a.last {
				cur = a.last + 1
				break
			}
			cur = o.ivs[j].last + 1
			j++
		}
		if cur <= a.last {
			out = append(out, interval{cur, a.last})
		}
	}
	s.ivs = out
}
