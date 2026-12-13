package locale

// Numeric represents a Number or BigInt value passed to FormatNumber.
type Numeric struct {
	// Kind selects which of Number and BigInt is meaningful.
	Kind NumericKind
	// Number is the value of a Number.
	Number float64
	// BigInt is the value of a BigInt as decimal digits with an optional leading
	// minus sign.
	BigInt string // decimal digits with optional leading "-"
}
