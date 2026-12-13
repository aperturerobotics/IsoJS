package run

import (
	"math"
	"strconv"
	"strings"
)

// Data is a JSON-like value exchanged with the host.
type Data struct {
	// Kind selects which of the other fields holds the value.
	Kind DataKind
	// Bool is the value of a DataBool.
	Bool bool
	// Number is the value of a DataNumber.
	Number float64
	// Str is the value of a DataString.
	Str HostString
	// Items holds the elements of a DataArray.
	Items []Data
	// Fields holds the key and value pairs of a DataObject.
	Fields []DataField
}

// ToJSONString encodes the data as compact JSON.
func (d Data) ToJSONString() string {
	var b strings.Builder
	d.writeJSON(&b)
	return b.String()
}

func (d Data) writeJSON(b *strings.Builder) {
	switch d.Kind {
	case DataBool:
		b.WriteString(strconv.FormatBool(d.Bool))
	case DataNumber:
		if math.IsNaN(d.Number) || math.IsInf(d.Number, 0) {
			b.WriteString("null")
		} else {
			b.WriteString(NumberToString(d.Number))
		}
	case DataString:
		writeJSONString(b, d.Str.ToStringLossy())
	case DataArray:
		b.WriteByte('[')
		for i, it := range d.Items {
			if i > 0 {
				b.WriteByte(',')
			}
			it.writeJSON(b)
		}
		b.WriteByte(']')
	case DataObject:
		b.WriteByte('{')
		for i, f := range d.Fields {
			if i > 0 {
				b.WriteByte(',')
			}
			writeJSONString(b, f.Key.ToStringLossy())
			b.WriteByte(':')
			f.Value.writeJSON(b)
		}
		b.WriteByte('}')
	default:
		b.WriteString("null")
	}
}
