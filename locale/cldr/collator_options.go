package cldr

// Strength is the comparison level a Collator compares through.
type Strength uint8

// Strengths; StrengthDefault leaves the locale's default, tertiary.
const (
	// StrengthDefault leaves the locale default, tertiary.
	StrengthDefault Strength = iota
	// StrengthPrimary compares base letters only.
	StrengthPrimary
	// StrengthSecondary also compares accents.
	StrengthSecondary
	// StrengthTertiary also compares case and variants.
	StrengthTertiary
	// StrengthQuaternary also compares shifted variable characters.
	StrengthQuaternary
	// StrengthIdentical also compares the NFD code points.
	StrengthIdentical
)

// AlternateHandling chooses whether variable characters, such as spaces
// and punctuation, are ignored below the quaternary level.
type AlternateHandling uint8

// Alternate handling values; AlternateDefault leaves the locale's.
const (
	// AlternateDefault leaves the locale default.
	AlternateDefault AlternateHandling = iota
	// AlternateNonIgnorable compares variable characters at every level.
	AlternateNonIgnorable
	// AlternateShifted ignores variable characters below the quaternary level.
	AlternateShifted
)

// CaseLevel turns on the case comparison between secondary and tertiary.
type CaseLevel uint8

// Case level values; CaseLevelDefault leaves it off.
const (
	// CaseLevelDefault leaves the case level off.
	CaseLevelDefault CaseLevel = iota
	// CaseLevelOff turns the case level off.
	CaseLevelOff
	// CaseLevelOn compares case after accents.
	CaseLevelOn
)

// MaxVariable is the highest group of characters AlternateShifted treats
// as variable.
type MaxVariable uint8

// Max variable groups; MaxVariableDefault leaves the locale's.
const (
	// MaxVariableDefault leaves the locale default.
	MaxVariableDefault MaxVariable = iota
	// MaxVariableSpace makes spaces variable.
	MaxVariableSpace
	// MaxVariablePunctuation makes spaces and punctuation variable.
	MaxVariablePunctuation
	// MaxVariableSymbol also makes symbols variable.
	MaxVariableSymbol
	// MaxVariableCurrency also makes currency symbols variable.
	MaxVariableCurrency
)

// CaseFirst is a "-u-kf-" preference.
type CaseFirst uint8

// Case first values; CaseFirstDefault leaves the locale's.
const (
	// CaseFirstDefault leaves the locale default.
	CaseFirstDefault CaseFirst = iota
	// CaseFirstFalse orders case by the tertiary weights alone.
	CaseFirstFalse
	// CaseFirstLower sorts lowercase first.
	CaseFirstLower
	// CaseFirstUpper sorts uppercase first.
	CaseFirstUpper
)

// Numeric is a "-u-kn-" preference.
type Numeric uint8

// Numeric values; NumericDefault leaves it off.
const (
	// NumericDefault leaves numeric ordering off.
	NumericDefault Numeric = iota
	// NumericFalse compares digits one at a time.
	NumericFalse
	// NumericTrue compares digit runs by numeric value.
	NumericTrue
)

// CollatorOptions are ICU4X's CollatorOptions; a zero field is unset.
type CollatorOptions struct {
	// Strength is the comparison level.
	Strength Strength
	// Alternate is the variable character handling.
	Alternate AlternateHandling
	// CaseLevel turns the case level on or off.
	CaseLevel CaseLevel
	// MaxVariable is the highest variable group.
	MaxVariable MaxVariable
}
