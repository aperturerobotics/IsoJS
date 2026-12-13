package runtime

// DataEntry is a key-value pair inside a DataObject.
type DataEntry struct {
	// Key is the property name.
	Key HostString
	// Value is the property value.
	Value Data
}
