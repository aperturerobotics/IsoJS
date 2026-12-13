package compiler

// Value represents a compile-time constant stored in Program.Consts.
type Value struct {
	// Kind selects which of the other fields holds the value.
	Kind ValueKind
	// Bool holds the value when Kind is ValueBool.
	Bool bool
	// Num holds the value when Kind is ValueNum.
	Num float64
	// Str holds the value when Kind is ValueStr.
	Str string
}
