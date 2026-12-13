package locale

// NumberOptions holds resolved Intl.NumberFormat options for decimal formatting.
type NumberOptions struct {
	NumberingSystem          *string
	MinimumIntegerDigits     uint8
	MinimumFractionDigits    uint8
	MaximumFractionDigits    uint8
	MinimumSignificantDigits uint8
	MaximumSignificantDigits uint8
	RoundingType             RoundingType
	RoundingIncrement        uint16
	RoundingMode             RoundingMode
	StripIfInteger           bool
	UseGrouping              Grouping
	SignDisplay              SignDisplay
}
