package host

// FnEntry is a host function the program holds: what it calls, and where it is.
type FnEntry struct {
	// Callee is what the function resolves to.
	Callee Callee
	// Label names it in errors: "fetch", "fs.readFile", "api.issues.list".
	Label string
	// Path is where it is among the run's host globals; nil inside a result.
	Path []HostString
	// Owner is the global whose snapshot hooks save the values it returns.
	Owner string
	// Installed marks a function among the globals, even where no path leads.
	Installed bool
	// Reclaimable lets GC reclaim the slot when its function object is swept.
	Reclaimable bool
}
