package vmcore

// DataField is one field of a DataObject, in order.
type DataField struct {
	// Key is the field's name.
	Key string
	// Value is the field's value.
	Value Data
}
