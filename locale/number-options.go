package locale

// NumberOptions holds resolved Intl.NumberFormat options for decimal formatting.
type NumberOptions struct {
	// NumberingSystem is the numbering system, or nil for the locale default.
	NumberingSystem *string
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
	// RoundingType picks fraction digits, significant digits, or the more or less
	// precise of the two.
	RoundingType RoundingType
	// RoundingIncrement is the increment that rounded values are a multiple of.
	RoundingIncrement uint16
	// RoundingMode is the rounding mode.
	RoundingMode RoundingMode
	// StripIfInteger drops the fraction when it is zero.
	StripIfInteger bool
	// UseGrouping says how digits are grouped.
	UseGrouping Grouping
	// SignDisplay says when the sign is shown.
	SignDisplay SignDisplay
}
