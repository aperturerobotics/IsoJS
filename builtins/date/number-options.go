package date

// NumberOptions holds validated Intl.NumberFormat options for decimal formatting.
type NumberOptions struct {
	// NumberingSystem is the numbering system name.
	NumberingSystem string
	// MinimumIntegerDigits is the minimum number of integer digits.
	MinimumIntegerDigits uint8
	// MinimumFractionDigits is the minimum number of fraction digits.
	MinimumFractionDigits uint8
	// MaximumFractionDigits is the maximum number of fraction digits.
	MaximumFractionDigits uint8
	// MinimumSignificantDigits is the minimum number of significant digits.
	MinimumSignificantDigits uint8
	// MaximumSignificantDigits is the maximum number of significant digits.
	MaximumSignificantDigits uint8
	// RoundingType selects between fraction digits, significant digits, and a
	// precision priority.
	RoundingType RoundingType
	// RoundingIncrement is the rounding increment, where zero means one.
	RoundingIncrement uint16
	// RoundingMode is the rounding mode.
	RoundingMode RoundingMode
	// StripIfInteger drops the fraction when the formatted value is an integer.
	StripIfInteger bool
	// UseGrouping is the digit grouping mode.
	UseGrouping Grouping
	// SignDisplay is the sign display mode.
	SignDisplay SignDisplay
}
