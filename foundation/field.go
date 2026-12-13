package foundation

// Field is an ordered key-value pair in a DataObject.
type Field struct {
	// Key is the property name.
	Key HostString
	// Value is the property value.
	Value Data
}
