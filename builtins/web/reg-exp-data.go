package web

// RegExpData holds a compiled regular expression's pattern, flags, and lastIndex.
type RegExpData struct {
	Source    string
	Flags     string
	LastIndex int
}
