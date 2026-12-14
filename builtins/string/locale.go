package strbuiltin

// Usage is the purpose a collator orders strings for.
type Usage int

const (
	// UsageSort orders strings for sorting.
	UsageSort Usage = iota
	// UsageSearch orders strings for matching.
	UsageSearch
)

// CaseFirst says which case a collator orders first, when set.
type CaseFirst int

const (
	// CaseFirstFalse uses the locale's default case order.
	CaseFirstFalse CaseFirst = iota
	// CaseFirstUpper orders upper case first.
	CaseFirstUpper
	// CaseFirstLower orders lower case first.
	CaseFirstLower
)

// Sensitivity is which differences between strings a collator reports.
type Sensitivity int

const (
	// SensitivityBase reports only base-letter differences.
	SensitivityBase Sensitivity = iota
	// SensitivityAccent also reports accents.
	SensitivityAccent
	// SensitivityCase also reports case.
	SensitivityCase
	// SensitivityVariant reports every difference.
	SensitivityVariant
)

// CollatorOptions are the resolved options of a localeCompare call that passed locales or options. Optional
// settings are nil when the call left them undefined.
type CollatorOptions struct {
	// Usage is whether the collator orders strings for sorting or for searching.
	Usage Usage
	// Collation is the requested collation, or nil when undefined.
	Collation *string
	// Numeric is whether digit runs compare by numeric value, or nil when
	// undefined.
	Numeric *bool
	// CaseFirst is which letter case orders first, or nil when undefined.
	CaseFirst *CaseFirst
	// Sensitivity is which differences between strings count as unequal, or nil
	// when undefined.
	Sensitivity *Sensitivity
	// IgnorePunctuation is whether punctuation is skipped when comparing.
	IgnorePunctuation bool
}

// CollatorProvider is a LocaleProvider that also honours collator options. When vm.Locale implements it,
// localeCompare calls CompareWithOptions instead of Compare; options is nil when the call passed neither locales nor
// options.
type CollatorProvider interface {
	LocaleProvider
	// CompareWithOptions compares a and b under the locale tags and options,
	// returning a negative, zero, or positive order.
	CompareWithOptions(a, b string, tags []string, options *CollatorOptions) (int, error)
}

// collatorOptionKeys are the options localeCompare reads, in the order it reads them.
var collatorOptionKeys = [...]string{
	"usage", "localeMatcher", "collation", "numeric", "caseFirst", "sensitivity", "ignorePunctuation",
}

// Positions of the options in collatorOptionKeys.
const (
	optUsage = iota
	optLocaleMatcher
	optCollation
	optNumeric
	optCaseFirst
	optSensitivity
	optIgnorePunctuation
	optCount
)
