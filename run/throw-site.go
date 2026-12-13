package run

// ThrowSite records where a value was thrown.
type ThrowSite struct {
	Source uint32
	Offset *uint32
	Trace  *string
}
