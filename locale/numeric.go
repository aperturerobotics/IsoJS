package locale

// Numeric represents a Number or BigInt value passed to FormatNumber.
type Numeric struct {
	Kind   NumericKind
	Number float64
	BigInt string // decimal digits with optional leading "-"
}
