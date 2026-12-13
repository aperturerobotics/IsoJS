package vmrt

// DataField is one ordered key/value pair in a DataObject.
type DataField struct {
	Key   HostString
	Value Data
}
