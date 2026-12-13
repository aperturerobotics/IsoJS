package run

// OwnSlot is an own property as a descriptor read sees it.
type OwnSlot struct {
	// Kind says whether the property is a data or an accessor property.
	Kind SlotKind
	// Value is the property's value, or its accessor pair.
	Value Value
	// Flags are the property's flag bits.
	Flags uint8
}
