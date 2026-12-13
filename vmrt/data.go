package vmrt

// Data is a JSON-compatible value crossing the host boundary with preserved
// object key order.
type Data struct {
	// Tag selects which of the other fields holds the value.
	Tag DataTag
	// Bool is the value of a DataBool value.
	Bool bool
	// Num is the value of a DataNumber value.
	Num float64
	// Int64 is the exact integer value of a DataNumber value when IsInt is set.
	Int64 int64
	// IsInt reports whether Int64 holds the number exactly.
	IsInt bool
	// Str is the value of a DataString value.
	Str HostString
	// Items holds the elements of a DataArray value.
	Items []Data
	// Fields holds the ordered fields of a DataObject value.
	Fields []DataField
}

// AsFloat64 returns the numeric value of a DataNumber.
func (d Data) AsFloat64() float64 {
	if d.IsInt {
		return float64(d.Int64)
	}
	return d.Num
}
