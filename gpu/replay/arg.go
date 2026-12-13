package replay

// Arg is a dynamically typed argument inside a GPU batch op.
type Arg struct {
	// Kind says which payload the Arg carries.
	Kind ArgKind
	// Bool is the payload of an ArgBool.
	Bool bool
	// Num is the payload of an ArgNum.
	Num float64
	// Str is the payload of an ArgStr.
	Str string
	// List is the payload of an ArgList.
	List []Arg
	// Map is the payload of an ArgMap.
	Map map[string]Arg
}
