package rt

// Property represents an own property slot on an Object.
type Property struct {
	Key   string
	Value Value
	Get   Value
	Set   Value
	Flags PropFlags
}
