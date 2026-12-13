package core

// Props stores an object's own properties in insertion order with O(1) lookup.
type Props struct {
	entries []PropEntry
	index   map[Atom]int
}

// Insert sets or updates a property with the given flags.
func (p *Props) Insert(key Atom, val Value, flags uint8) {
	if p.index != nil {
		if idx, ok := p.index[key]; ok {
			p.entries[idx].Value = val
			p.entries[idx].Flags = flags
			return
		}
	}
	p.PushNew(key, val, flags)
}

// PushNew appends a property known not to exist yet.
func (p *Props) PushNew(key Atom, val Value, flags uint8) {
	if p.index == nil {
		p.index = make(map[Atom]int)
	}
	p.index[key] = len(p.entries)
	p.entries = append(p.entries, PropEntry{Key: key, Value: val, Flags: flags})
}

// Get returns the value of an own property if present.
func (p *Props) Get(key Atom) (Value, bool) {
	// Look up key in the index map when initialized.
	if p.index == nil {
		return UndefValue(), false
	}
	idx, ok := p.index[key]
	if !ok {
		return UndefValue(), false
	}
	return p.entries[idx].Value, true
}

// GetEntry returns the full property entry if present.
func (p *Props) GetEntry(key Atom) (PropEntry, bool) {
	// Look up the full descriptor entry when initialized.
	if p.index == nil {
		return PropEntry{}, false
	}
	idx, ok := p.index[key]
	if !ok {
		return PropEntry{}, false
	}
	return p.entries[idx], true
}

// Clone returns a deep copy of the property table.
func (p *Props) Clone() Props {
	// Return an empty table when there are no entries, otherwise copy the entries
	// and rebuild the key index.
	if len(p.entries) == 0 {
		return Props{}
	}
	entries := make([]PropEntry, len(p.entries))
	copy(entries, p.entries)
	index := make(map[Atom]int, len(p.index))
	for k, v := range p.index {
		index[k] = v
	}
	return Props{entries: entries, index: index}
}
