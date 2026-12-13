package reach

// HostState holds references tracked by the VM's host bridge.
type HostState struct {
	// Queued is the host calls and work items waiting to run.
	Queued []HostQueued
	// TaskTags is the object ids the host bridge keeps alive as task tags.
	TaskTags []Id
	// CallPromises is the promises of in-flight host calls.
	CallPromises []Id
	// RestartIds is the object ids the host bridge keeps alive for restarts.
	RestartIds []Id
	// Suggestions is the object ids of the suggestions the host bridge holds.
	Suggestions []Id
	// PromiseLike is the object the host bridge treats as a promise, or nil when
	// none is set.
	PromiseLike *Id
	// Unhandled is the rejections no handler has taken.
	Unhandled []UnhandledRejection
	// ModulesLoaded is the values of the modules loaded so far.
	ModulesLoaded []Value
	// Namespaces is the values of the namespaces the program exposes.
	Namespaces []Value
	// HostNamespaces is the names of the namespaces the host supplies.
	HostNamespaces []Atom
}
