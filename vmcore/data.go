package vmcore

// Data is a JSON-shaped value exchanged with the host.
type Data struct {
	// Kind is which JSON shape the value has, and so which of the other fields it
	// uses.
	Kind DataKind
	// Bool is the value of a DataBool.
	Bool bool
	// Number is the value of a DataNumber.
	Number float64
	// String is the value of a DataString.
	String string
	// Items holds the elements of a DataArray, in order.
	Items []Data
	// Fields holds the fields of a DataObject, in order.
	Fields []DataField
}
