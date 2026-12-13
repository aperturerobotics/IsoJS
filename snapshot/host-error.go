package snapshot

// HostError describes a JS error crossing the host boundary.
type HostError struct {
	// Name is the error class name.
	Name HostString
	// Message is the error message.
	Message HostString
	// Cause is the optional cause error.
	Cause *HostValue
	// Fields are the extra own properties.
	Fields []HostField
}
