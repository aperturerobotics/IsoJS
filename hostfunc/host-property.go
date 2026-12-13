package hostfunc

// HostProperty is an ordered key-value pair on a HostValue object or function.
type HostProperty struct {
	// Key is the property name.
	Key HostString
	// Value is the property value.
	Value HostValue
}
