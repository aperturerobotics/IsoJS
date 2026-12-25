package vm

import "slices"

// keySet is a set of property keys. The first eight sit in the set itself, so
// a small one allocates nothing; a larger one is a map, so a lookup costs the
// same however many keys a program names. The zero value is empty. A copy is
// for reading only.
type keySet struct {
	few  [8]Atom
	n    int
	many map[Atom]struct{}
}

// add puts key in s.
func (s *keySet) add(key Atom) {
	if s.many == nil && s.n < len(s.few) {
		s.few[s.n] = key
		s.n++
		return
	}
	if s.many == nil {
		s.many = make(map[Atom]struct{}, 2*len(s.few))
		for _, k := range s.few {
			s.many[k] = struct{}{}
		}
	}
	s.many[key] = struct{}{}
}

// has reports whether key is in s.
func (s *keySet) has(key Atom) bool {
	if s.many != nil {
		_, ok := s.many[key]
		return ok
	}
	return slices.Contains(s.few[:s.n], key)
}
