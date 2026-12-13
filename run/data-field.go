package run

// DataField is one key/value pair of an object Data.
type DataField struct {
	// Key is the field name.
	Key HostString
	// Value is the field's value.
	Value Data
}
