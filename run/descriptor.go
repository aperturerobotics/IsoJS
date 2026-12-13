package run

// Descriptor is a property descriptor; nil fields are absent.
type Descriptor struct {
	Value        *Value
	Get          *Value
	Set          *Value
	Writable     *bool
	Enumerable   *bool
	Configurable *bool
}
