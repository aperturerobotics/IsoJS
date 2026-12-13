package vmrt

// DataField is one ordered key/value pair in a DataObject.
type DataField struct {
	// Key is the field name.
	Key HostString
	// Value is the field value.
	Value Data
}
