package run

// Props is an object's ordered own properties.
type Props struct {
	// Items are the properties in definition order.
	Items []Prop
}

// Find returns the index of key, or -1.
func (p *Props) Find(key Atom) int {
	for i := range p.Items {
		if p.Items[i].Key == key {
			return i
		}
	}
	return -1
}

// Prop returns the property for key, or nil.
func (p *Props) Prop(key Atom) *Prop {
	if i := p.Find(key); i >= 0 {
		return &p.Items[i]
	}
	return nil
}

// SetOrPush replaces key's value and flags, or appends a new property.
func (p *Props) SetOrPush(key Atom, val Value, flags uint8) {
	if i := p.Find(key); i >= 0 {
		p.Items[i].Val = val
		p.Items[i].Flags = flags
		return
	}
	p.Items = append(p.Items, Prop{Key: key, Val: val, Flags: flags})
}
