package reach

// HostState holds references tracked by the VM's host bridge.
type HostState struct {
	Queued         []HostQueued
	TaskTags       []Id
	CallPromises   []Id
	RestartIds     []Id
	Suggestions    []Id
	PromiseLike    *Id
	Unhandled      []UnhandledRejection
	ModulesLoaded  []Value
	Namespaces     []Value
	HostNamespaces []Atom
}
