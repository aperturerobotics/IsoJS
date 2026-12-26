package vm

// BindingKind says how the programs of a session may use a global that an
// earlier program bound with OpBindGlobal.
type BindingKind uint8

const (
	// BindingLet is a let or class, which any program may assign.
	BindingLet BindingKind = iota
	// BindingConst is a const, which no program may assign.
	BindingConst
	// BindingVar is a var or function, which any program may assign, and which
	// a later var or function of its name shares.
	BindingVar
)
