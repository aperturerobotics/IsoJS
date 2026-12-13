package modules

// CachedCompiled is a compiled module of the graph, with its effective top-level await.
type CachedCompiled struct {
	// Module is the compiled module.
	Module CompiledModule
	// HasTLA is kept with the module so a cache entry is complete; edges carry the flag the runtime reads.
	HasTLA bool
}
