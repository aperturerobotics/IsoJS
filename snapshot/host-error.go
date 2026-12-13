package snapshot

// HostError describes a JS error crossing the host boundary.
type HostError struct {
	Name    HostString
	Message HostString
	Cause   *HostValue
	Fields  []HostField
}
