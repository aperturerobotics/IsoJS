package modules

// LowerKind distinguishes lowering an entry script from lowering an imported module.
type LowerKind struct {
	IsEntry bool
	HasTLA  bool
}
