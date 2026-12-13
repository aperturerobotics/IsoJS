package replay

// Arg is a dynamically typed argument inside a GPU batch op.
type Arg struct {
	Kind ArgKind
	Bool bool
	Num  float64
	Str  string
	List []Arg
	Map  map[string]Arg
}
