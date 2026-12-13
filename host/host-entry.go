package host

// HostEntry is one key/value pair of a host object.
type HostEntry struct {
	// Key is the field name.
	Key string
	// Value is the field value.
	Value HostValue
}
