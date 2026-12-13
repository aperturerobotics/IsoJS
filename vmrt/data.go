package vmrt

// Data is a JSON-compatible value crossing the host boundary with preserved
// object key order.
type Data struct {
	Tag    DataTag
	Bool   bool
	Num    float64
	Int64  int64
	IsInt  bool
	Str    HostString
	Items  []Data
	Fields []DataField
}

// AsFloat64 returns the numeric value of a DataNumber.
func (d Data) AsFloat64() float64 {
	if d.IsInt {
		return float64(d.Int64)
	}
	return d.Num
}
