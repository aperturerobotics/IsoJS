package run

// Descriptor is a property descriptor; nil fields are absent.
type Descriptor struct {
	// Value is the data value to set, or nil when absent.
	Value *Value
	// Get is the getter to set, or nil when absent.
	Get *Value
	// Set is the setter to set, or nil when absent.
	Set *Value
	// Writable is the writable attribute, or nil when absent.
	Writable *bool
	// Enumerable is the enumerable attribute, or nil when absent.
	Enumerable *bool
	// Configurable is the configurable attribute, or nil when absent.
	Configurable *bool
}
