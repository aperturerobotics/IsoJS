package strbuiltin

// Property is an own property of an object: a data value or an accessor.
type Property struct {
	Key          PropKey
	Value        Value
	Getter       Value // a function, or undefined for a data property
	Writable     bool
	Enumerable   bool
	Configurable bool
}
