package reach

// HostQueued represents a queued host call or background work item.
type HostQueued struct {
	// Kind says whether the item is a host call or background work.
	Kind HostQueuedKind
	// Primary is the object the item acts on.
	Primary Id
	// Promise is the promise the item settles.
	Promise Id
}
