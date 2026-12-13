package modules

// LowerKind distinguishes lowering an entry script from lowering an imported module.
type LowerKind struct {
	// IsEntry is true when lowering an entry script instead of an imported module.
	IsEntry bool
	// HasTLA is true when the lowered module has top-level await.
	HasTLA bool
}
