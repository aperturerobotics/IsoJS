package modules

// ResolvedGraph is a fully discovered and compiled module graph, ready to be merged into a module system's cache.
type ResolvedGraph struct {
	// Compiled holds the compiled modules, by id and kind.
	Compiled map[ModuleKey]CachedCompiled
	// Values holds the values an EdgeValue names, by id.
	Values map[string]HostValue
	// Edges holds what each import resolved to.
	Edges map[EdgeKey]ResolvedEdge
	// RootHasTLA is whether the entry (or dynamic root) is async, directly or through an import.
	RootHasTLA bool
	// EntryLowered is the lowered entry, when the graph was built for an entry.
	EntryLowered *LoweredModule
	// RootID is the root module's id, when HasRootID reports the graph was built for a dynamic root.
	RootID string
	// HasRootID is whether the graph was built for a dynamic root, which RootID
	// names.
	HasRootID bool
	// LoadedCount is how many modules and values were loaded.
	LoadedCount int
}
