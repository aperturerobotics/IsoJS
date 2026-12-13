package snapshot

// DataField pairs a HostString key with a Data value.
type DataField struct {
	// Key is the field name.
	Key HostString
	// Val is the field value.
	Val Data
}
