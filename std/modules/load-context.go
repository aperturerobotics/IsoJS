package modules

// LoadContext describes one import to a ContextLoader and records how the loader answered it.
type LoadContext struct {
	kind       ImportKind
	kindAware  bool
	cachedJSON bool
}

// Kind returns how the module is imported.
func (c *LoadContext) Kind() ImportKind {
	return c.kind
}

// MarkKindAware records that the loader answered for the import's kind, so it is told of JSON compilations.
func (c *LoadContext) MarkKindAware() {
	c.kindAware = true
}

// MarkCachedJSON records that a compiled module handed out for a JSON import is the loader's cached JSON
// compilation, not a module the embedder compiled.
func (c *LoadContext) MarkCachedJSON() {
	c.cachedJSON = true
}
