package snapshot

// PropSlot represents an own property descriptor on an object.
type PropSlot struct {
	// Value is the data property value.
	Value Value
	// Getter is the accessor function when HasGetter is set.
	Getter Value
	// HasGetter reports that the property is an accessor.
	HasGetter bool
	// Enumerable reports that the property is listed by enumeration.
	Enumerable bool
	// Writable reports that the property value may be assigned.
	Writable bool
	// Configurable reports that the property may be deleted or redefined.
	Configurable bool
}
