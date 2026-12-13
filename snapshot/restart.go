package snapshot

// Restart represents a suspended host call queued to restart upon resume.
type Restart struct {
	Call        uint64
	Label       string
	Kind        CallKind
	Promise     ID
	Args        []HostValue
	Key         string
	DurableData *Data
}
