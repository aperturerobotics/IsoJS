package compiler

// SpreadComma places a spread followed by a comma in an array or object
// literal, for the error an assignment target reports.
type SpreadComma struct {
	// Spread is the offset of the spread's "...".
	Spread uint32
	// Comma is the offset of the comma after it.
	Comma uint32
	// Trailing reports that the literal closes after the comma.
	Trailing bool
}
