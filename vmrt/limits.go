package vmrt

// Limits holds configurable per-run resource limits.
type Limits struct {
	// MaxValueDepth overrides the default nesting bound for host-boundary
	// conversions when non-nil.
	MaxValueDepth *int
}
