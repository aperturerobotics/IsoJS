package object

import (
	"slices"

	"github.com/aperturerobotics/isojs/value"
)

// Props holds insertion-ordered properties. Small objects scan linearly;
// larger ones keep a hash index from key to position.
type Props struct {
	// Items holds the properties in insertion order.
	Items Items
	index map[Atom]uint32
}

// ReserveExact makes room for exactly n more properties, for an object whose
// property count is known when it is made.
func (p *Props) ReserveExact(n int) {
	own := p.Items.Own()
	reserveExact(own, n)
}

// DefineField defines key with FlagDefault, replacing any existing value and
// flags. Small pre-sized objects take a fast path that skips the index.
func (p *Props) DefineField(key Atom, v value.Value) {
	// Fast path: unindexed, owned, and with spare capacity.
	if p.index == nil && !p.Items.shared && len(p.Items.props) < indexThreshold && len(p.Items.props) < cap(p.Items.props) {
		items := p.Items.props
		for i := range items {
			if items[i].Key == key {
				items[i].SetValue(v)
				items[i].Flags = FlagDefault
				return
			}
		}
		p.Items.props = append(items, NewProp(key, v, FlagDefault))
		return
	}

	// General path.
	if i, ok := p.Find(key); ok {
		own := *p.Items.Own()
		own[i].SetValue(v)
		own[i].Flags = FlagDefault
		return
	}
	p.PushNew(key, v, FlagDefault)
}

// Shared returns Props reading these properties in place, copied on first
// write. The receiver's properties must not change afterwards.
func (p *Props) Shared() Props {
	return Props{Items: NewSharedItems(p.Items.props), index: cloneIndex(p.index)}
}

// Clone returns an independent copy; shared items stay shared.
func (p *Props) Clone() Props {
	return Props{Items: p.Items.Clone(), index: cloneIndex(p.index)}
}

// Find returns the position of key and whether it is present.
func (p *Props) Find(key Atom) (int, bool) {
	if p.index != nil {
		i, ok := p.index[key]
		return int(i), ok
	}
	for i := range p.Items.props {
		if p.Items.props[i].Key == key {
			return i, true
		}
	}
	return 0, false
}

// Get returns the value of key and whether it is present.
func (p *Props) Get(key Atom) (value.Value, bool) {
	i, ok := p.Find(key)
	if !ok {
		return value.Undef(), false
	}
	return p.Items.props[i].Value(), true
}

// Prop returns a copy of the property key, data or accessor, and whether it
// is present.
func (p *Props) Prop(key Atom) (Prop, bool) {
	i, ok := p.Find(key)
	if !ok {
		return Prop{}, false
	}
	return p.Items.props[i], true
}

// Insert sets key's value, keeping its flags if present, or appends it with
// flags if absent.
func (p *Props) Insert(key Atom, v value.Value, flags uint8) {
	if i, ok := p.Find(key); ok {
		(*p.Items.Own())[i].SetValue(v)
		return
	}
	p.PushNew(key, v, flags)
}

// PushNew appends a key known to be absent.
func (p *Props) PushNew(key Atom, v value.Value, flags uint8) {
	// Reserve space for the initial small allocation and append the new property.
	i := p.Items.Len()

	// The first allocation holds two properties: most objects are small.
	if p.Items.capacity() == 0 {
		n := p.Items.Len()
		reserveExact(p.Items.Own(), max(n, minInitialPropsCap))
	}
	own := p.Items.Own()
	*own = append(*own, NewProp(key, v, flags))

	// Maintain or build the index.
	if p.index != nil {
		p.index[key] = uint32(i)
	} else if len(*own) > indexThreshold {
		p.rebuildIndex()
	}
}

// InsertBefore puts a key known to be absent just before the property
// before, or last if before is absent.
func (p *Props) InsertBefore(before, key Atom, v value.Value, flags uint8) {
	// Find the property to insert before, or append when it is absent.
	i, ok := p.Find(before)
	if !ok {
		p.PushNew(key, v, flags)
		return
	}
	own := p.Items.Own()
	*own = slices.Insert(*own, i, NewProp(key, v, flags))
	if p.index != nil || len(*own) > indexThreshold {
		p.rebuildIndex()
	}
}

// Remove deletes key and reports whether it was present.
func (p *Props) Remove(key Atom) bool {
	// Find the property and cut it out of the items.
	i, ok := p.Find(key)
	if !ok {
		return false
	}
	own := p.Items.Own()
	*own = slices.Delete(*own, i, i+1)
	if p.index != nil {
		p.rebuildIndex()
	}
	return true
}

// Len returns the number of properties.
func (p *Props) Len() int { return p.Items.Len() }

// rebuildIndex recomputes the key-to-position index from the items.
func (p *Props) rebuildIndex() {
	m := make(map[Atom]uint32, len(p.Items.props))
	for i := range p.Items.props {
		m[p.Items.props[i].Key] = uint32(i)
	}
	p.index = m
}
