package object

// Payload holds runtime-owned data for a kind whose concrete type lives
// outside this package. Clone copies it through Cloner when it implements it,
// and shares it otherwise.
type Payload struct {
	// Data is the runtime's data.
	Data any
}

// Clone returns a copy of p.
func (p *Payload) Clone() *Payload {
	if p == nil {
		return nil
	}
	if c, ok := p.Data.(Cloner); ok {
		return &Payload{Data: c.Clone()}
	}
	return &Payload{Data: p.Data}
}
