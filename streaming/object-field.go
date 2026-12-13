package streaming

// ObjectField is an ordered key-value pair on a HostValue object.
type ObjectField struct {
	// Key is the field name.
	Key string
	// Value is the field value.
	Value HostValue
}
