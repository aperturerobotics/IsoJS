package reach

// HostQueued represents a queued host call or background work item.
type HostQueued struct {
	Kind    HostQueuedKind
	Primary Id
	Promise Id
}
