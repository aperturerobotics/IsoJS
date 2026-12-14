package strbuiltin

// Object is a heap-allocated object.
type Object struct {
	// Kind is the kind of object, which selects how its other fields are used.
	Kind ObjKind
	// Proto is the prototype of the object.
	Proto ObjID

	props []Property
	index map[PropKey]int

	// Items holds the elements of an array.
	Items []Value

	// Fn is the native function that runs when a function object is called.
	Fn NativeFunc
	// Name is the name of a function object.
	Name string
	// Length is the declared parameter count of a function object.
	Length int
	// Data is an extra value slot of the object that this package never reads.
	Data Value
	// Fast is the fast-path identity of a native Math function, or FastNone.
	Fast FastMath
	// NotCallback excludes the function from callback sites; wrap it in an arrow
	// function instead.
	NotCallback bool

	// RegExp holds the compiled pattern of a RegExp object.
	RegExp *RegExpData

	// Time holds the time value of a Date object.
	Time float64

	// Iterator slots: the iterated string or array and the next position.
	iterText   string
	iterTarget ObjID
	iterPos    int
}
