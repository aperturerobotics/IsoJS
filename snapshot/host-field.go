package snapshot

// HostField pairs a HostString key with a HostValue.
type HostField struct {
	// Key is the property name.
	Key HostString
	// Val is the property value.
	Val HostValue
}
