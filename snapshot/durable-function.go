package snapshot

// DurableFunction describes a durable host function whose in-flight state can be suspended.
type DurableFunction struct {
	Name       string
	Length     uint32
	Properties []HostField
}
