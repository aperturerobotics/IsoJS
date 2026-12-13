package vmcore

// Data is a JSON-shaped value exchanged with the host.
type Data struct {
	Kind   DataKind
	Bool   bool
	Number float64
	String string
	Items  []Data
	Fields []DataField
}
