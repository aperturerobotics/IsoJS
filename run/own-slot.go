package run

// OwnSlot is an own property as a descriptor read sees it.
type OwnSlot struct {
	Kind  SlotKind
	Value Value
	Flags uint8
}
