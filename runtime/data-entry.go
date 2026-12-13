package runtime

// DataEntry is a key-value pair inside a DataObject.
type DataEntry struct {
	Key   HostString
	Value Data
}
