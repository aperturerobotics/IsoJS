package snapshot

// PropSlot represents an own property descriptor on an object.
type PropSlot struct {
	Value        Value
	Getter       Value
	HasGetter    bool
	Enumerable   bool
	Writable     bool
	Configurable bool
}
