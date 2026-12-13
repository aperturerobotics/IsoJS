package locale

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/aperturerobotics/isojs/hostfunc"
)

// HostString is the host-boundary string type used by LocaleProvider.Compare.
// It aliases hostfunc.HostString so callers can pass values interchangeably.
type HostString = hostfunc.HostString

const (
	msPerSecond = 1000
	nsPerMS     = 1_000_000
)

// LocaleProvider formats dates and numbers and compares strings according to locale rules.
type LocaleProvider interface {
	// FormatDate formats a valid Date (milliseconds since Unix epoch) according to options.
	FormatDate(timeMs float64, locales []string, options DateOptions) (string, error)
	// FormatNumber formats a Number or BigInt in decimal style according to options.
	FormatNumber(number Numeric, locales []string, options NumberOptions) (string, error)
	// Compare compares two strings for localeCompare, returning -1, 0, or 1.
	// options is nil when the caller supplied neither locales nor options.
	Compare(a, b HostString, locales []string, options *CollatorOptions) (int, error)
}

// DateKind selects which toLocale*String method formats a Date.
type DateKind uint8

const (
	DateKindDateTime DateKind = iota
	DateKindDate
	DateKindTime
)

// HourCycle specifies the clock hour cycle.
type HourCycle uint8

const (
	HourCycleH11 HourCycle = iota
	HourCycleH12
	HourCycleH23
	HourCycleH24
)

// Style specifies preset formatting styles for dateStyle and timeStyle.
type Style uint8

const (
	StyleFull Style = iota
	StyleLong
	StyleMedium
	StyleShort
)

// Width specifies display width for weekday, era, and dayPeriod.
type Width uint8

const (
	WidthNarrow Width = iota
	WidthShort
	WidthLong
)

// Digits specifies numeric or two-digit representation for date/time fields.
type Digits uint8

const (
	DigitsNumeric Digits = iota
	DigitsTwoDigit
)

// Month specifies display formatting for month fields.
type Month uint8

const (
	MonthNumeric Month = iota
	MonthTwoDigit
	MonthNarrow
	MonthShort
	MonthLong
)

// TimeZoneName specifies how the time zone name is formatted.
type TimeZoneName uint8

const (
	TimeZoneNameShort TimeZoneName = iota
	TimeZoneNameLong
	TimeZoneNameShortOffset
	TimeZoneNameLongOffset
	TimeZoneNameShortGeneric
	TimeZoneNameLongGeneric
)

// DateOptions holds resolved Intl.DateTimeFormat options for a toLocale*String call.
type DateOptions struct {
	Kind                   DateKind
	Calendar               *string
	Hour12                 *bool
	HourCycle              *HourCycle
	TimeZone               *string
	DateStyle              *Style
	TimeStyle              *Style
	Weekday                *Width
	Era                    *Width
	Year                   *Digits
	Month                  *Month
	Day                    *Digits
	DayPeriod              *Width
	Hour                   *Digits
	Minute                 *Digits
	Second                 *Digits
	FractionalSecondDigits *uint8
	TimeZoneName           *TimeZoneName
}

// NumericKind discriminates between a floating-point Number and a BigInt.
type NumericKind uint8

const (
	NumericKindNumber NumericKind = iota
	NumericKindBigInt
)

// Numeric represents a Number or BigInt value passed to FormatNumber.
type Numeric struct {
	Kind   NumericKind
	Number float64
	BigInt string // decimal digits with optional leading "-"
}

// NumericNumber constructs a Numeric holding a float64 Number.
func NumericNumber(n float64) Numeric {
	return Numeric{Kind: NumericKindNumber, Number: n}
}

// NumericBigInt constructs a Numeric holding a decimal BigInt string.
func NumericBigInt(digits string) Numeric {
	return Numeric{Kind: NumericKindBigInt, BigInt: digits}
}

// RoundingType corresponds to ECMA-402 [[RoundingType]].
type RoundingType uint8

const (
	RoundingTypeFractionDigits RoundingType = iota
	RoundingTypeSignificantDigits
	RoundingTypeMorePrecision
	RoundingTypeLessPrecision
)

// RoundingMode specifies how fractional digits are rounded.
type RoundingMode uint8

const (
	RoundingModeCeil RoundingMode = iota
	RoundingModeFloor
	RoundingModeExpand
	RoundingModeTrunc
	RoundingModeHalfCeil
	RoundingModeHalfFloor
	RoundingModeHalfExpand
	RoundingModeHalfTrunc
	RoundingModeHalfEven
)

// Grouping controls digit group separator placement.
type Grouping uint8

const (
	GroupingAuto Grouping = iota
	GroupingAlways
	GroupingMin2
	GroupingNever
)

// SignDisplay controls when a plus or minus sign is displayed.
type SignDisplay uint8

const (
	SignDisplayAuto SignDisplay = iota
	SignDisplayNever
	SignDisplayAlways
	SignDisplayExceptZero
	SignDisplayNegative
)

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

// Usage specifies whether a collator is used for sorting or searching.
type Usage uint8

const (
	UsageSort Usage = iota
	UsageSearch
)

// CaseFirst specifies whether uppercase or lowercase sorts first.
type CaseFirst uint8

const (
	CaseFirstUpper CaseFirst = iota
	CaseFirstLower
	CaseFirstFalse
)

// Sensitivity specifies which string differences affect collation.
type Sensitivity uint8

const (
	SensitivityBase Sensitivity = iota
	SensitivityAccent
	SensitivityCase
	SensitivityVariant
)

// CollatorOptions holds resolved Intl.Collator options for localeCompare.
type CollatorOptions struct {
	Usage             Usage
	Collation         *string
	Numeric           *bool
	CaseFirst         *CaseFirst
	Sensitivity       *Sensitivity
	IgnorePunctuation bool
}

// FallbackLocale is a locale-independent provider: Dates in UTC ISO-8601,
// numbers as plain decimal strings, and strings compared by UTF-16 code units.
type FallbackLocale struct{}

// FormatDate formats timeMs as UTC ISO-8601 date, time, or full timestamp.
func (FallbackLocale) FormatDate(timeMs float64, _ []string, options DateOptions) (string, error) {
	// Guard against NaN, infinite, or out-of-range timestamps.
	if !hostfunc.IsValidTime(timeMs) {
		return hostfunc.InvalidDateString, nil
	}
	iso := hostfunc.FormatISOString(timeMs)
	tIdx := strings.IndexByte(iso, 'T')
	switch options.Kind {
	case DateKindDate:
		return iso[:tIdx], nil
	case DateKindTime:
		return iso[tIdx+1:], nil
	default:
		return iso, nil
	}
}

// FormatNumber formats number in plain decimal notation without locale grouping.
func (FallbackLocale) FormatNumber(number Numeric, _ []string, _ NumberOptions) (string, error) {
	if number.Kind == NumericKindBigInt {
		return number.BigInt, nil
	}
	return formatJSFloat(number.Number), nil
}

func formatJSFloat(n float64) string {
	// Handle special IEEE-754 values per JS Number.prototype.toString.
	if math.IsNaN(n) {
		return "NaN"
	}
	if math.IsInf(n, 1) {
		return "Infinity"
	}
	if math.IsInf(n, -1) {
		return "-Infinity"
	}
	if n == 0 {
		return "0"
	}

	// JS uses plain decimal notation for magnitudes in [1e-6, 1e21).
	if abs := math.Abs(n); abs >= 1e-6 && abs < 1e21 {
		return strconv.FormatFloat(n, 'f', -1, 64)
	}

	// Otherwise use exponent notation without zero-padding the exponent ("1e-7", "1e+21").
	mantissa, exp, _ := strings.Cut(strconv.FormatFloat(n, 'e', -1, 64), "e")
	return mantissa + "e" + exp[:1] + strings.TrimLeft(exp[1:], "0")
}

// Compare orders two HostStrings by their UTF-16 code units.
func (FallbackLocale) Compare(a, b HostString, _ []string, _ *CollatorOptions) (int, error) {
	return compareUTF16(a.ToUTF16(), b.ToUTF16()), nil
}

func compareUTF16(a, b []uint16) int {
	// Lexicographically compare UTF-16 code unit slices.
	limit := min(len(a), len(b))
	for i := range limit {
		if a[i] < b[i] {
			return -1
		}
		if a[i] > b[i] {
			return 1
		}
	}
	if len(a) < len(b) {
		return -1
	}
	if len(a) > len(b) {
		return 1
	}
	return 0
}

// IcuLocale provides locale-aware date formatting, decimal number formatting,
// and string collation.
type IcuLocale struct{}

// FormatDate formats timeMs using the requested time zone, styles, and date/time fields.
func (IcuLocale) FormatDate(timeMs float64, _ []string, options DateOptions) (string, error) {
	// Reject invalid timestamps and resolve the target time zone.
	if !hostfunc.IsValidTime(timeMs) {
		return hostfunc.InvalidDateString, nil
	}
	loc := time.UTC
	if options.TimeZone != nil && *options.TimeZone != "" {
		loaded, err := time.LoadLocation(*options.TimeZone)
		if err != nil {
			return "", fmt.Errorf("Invalid time zone specified: %s", *options.TimeZone)
		}
		loc = loaded
	}

	// Convert epoch milliseconds into a time.Time in the resolved zone.
	whole := int64(math.Trunc(timeMs))
	sec := whole / msPerSecond
	remMS := whole % msPerSecond
	if remMS < 0 {
		remMS += msPerSecond
		sec--
	}
	t := time.Unix(sec, remMS*nsPerMS).In(loc)
	switch options.Kind {
	case DateKindDate:
		return t.Format("2006-01-02"), nil
	case DateKindTime:
		return formatTimePart(t, options), nil
	default:
		return t.Format("2006-01-02") + " " + formatTimePart(t, options), nil
	}
}

func formatTimePart(t time.Time, options DateOptions) string {
	// Resolve the hour cycle: hour12 overrides hourCycle, and the default is h23.
	cycle := HourCycleH23
	if options.Hour12 != nil {
		if *options.Hour12 {
			cycle = HourCycleH12
		}
	} else if options.HourCycle != nil {
		cycle = *options.HourCycle
	}

	// Map the 0-23 clock hour onto the resolved cycle's displayed hour.
	hour := t.Hour()
	suffix := ""
	switch cycle {
	case HourCycleH11, HourCycleH12:
		suffix = " AM"
		if hour >= 12 {
			suffix = " PM"
		}
		hour %= 12
		if cycle == HourCycleH12 && hour == 0 {
			hour = 12
		}
	case HourCycleH24:
		if hour == 0 {
			hour = 24
		}
	}
	return fmt.Sprintf("%02d:%02d:%02d%s", hour, t.Minute(), t.Second(), suffix)
}

// FormatNumber formats number according to grouping, sign display, and fraction digit options.
func (IcuLocale) FormatNumber(number Numeric, _ []string, options NumberOptions) (string, error) {
	minFrac := int(options.MinimumFractionDigits)
	maxFrac := max(int(options.MaximumFractionDigits), minFrac)

	// BigInt values are exact integers, so they skip rounding entirely.
	if number.Kind == NumericKindBigInt {
		neg := strings.HasPrefix(number.BigInt, "-")
		digits := strings.TrimPrefix(number.BigInt, "-")
		return finishNumber(digits, "", minFrac, neg, options), nil
	}

	// Handle non-finite floats before rounding.
	n := number.Number
	if math.IsNaN(n) {
		return "NaN", nil
	}
	if math.IsInf(n, 1) {
		return "∞", nil
	}
	if math.IsInf(n, -1) {
		return "-∞", nil
	}

	// Round the shortest exact decimal form of |n| so binary noise never
	// influences the result (e.g. 1.005 rounds half-expand to 1.01).
	neg := math.Signbit(n)
	exact := strconv.FormatFloat(math.Abs(n), 'f', -1, 64)
	intPart, fracPart := roundDecimal(exact, maxFrac, options.RoundingMode, neg)
	return finishNumber(intPart, fracPart, minFrac, neg, options), nil
}

// finishNumber trims or pads the fraction digits to the configured minimums,
// pads the integer digits, and applies sign display and grouping.
func finishNumber(intPart, fracPart string, minFrac int, neg bool, options NumberOptions) string {
	isZero := strings.Trim(intPart, "0") == "" && strings.Trim(fracPart, "0") == ""
	if options.StripIfInteger && strings.Trim(fracPart, "0") == "" {
		fracPart = ""
	} else {
		fracPart = strings.TrimRight(fracPart, "0")
		if pad := minFrac - len(fracPart); pad > 0 {
			fracPart += strings.Repeat("0", pad)
		}
	}
	if pad := int(options.MinimumIntegerDigits) - len(intPart); pad > 0 {
		intPart = strings.Repeat("0", pad) + intPart
	}
	return applySignAndGrouping(intPart, fracPart, neg, isZero, options)
}

// roundDecimal rounds the non-negative decimal string exact to at most decimals
// fraction digits. Modes are applied to the signed value, so neg reports whether
// the original number was negative (which matters for ceil/floor variants).
func roundDecimal(exact string, decimals int, mode RoundingMode, neg bool) (intPart, fracPart string) {
	intPart, fracPart, _ = strings.Cut(exact, ".")
	if len(fracPart) <= decimals {
		return intPart, fracPart
	}
	kept, dropped := fracPart[:decimals], fracPart[decimals:]
	if strings.Trim(dropped, "0") == "" {
		return intPart, kept
	}

	// Classify the discarded tail relative to one half of the last kept unit.
	tail := strings.TrimRight(dropped[1:], "0")
	aboveHalf := dropped[0] > '5' || (dropped[0] == '5' && tail != "")
	isHalf := dropped[0] == '5' && tail == ""

	// Decide whether to increase the magnitude of the kept digits.
	var up bool
	switch mode {
	case RoundingModeCeil:
		up = !neg
	case RoundingModeFloor:
		up = neg
	case RoundingModeExpand:
		up = true
	case RoundingModeTrunc:
		up = false
	default:
		up = aboveHalf
		if isHalf {
			switch mode {
			case RoundingModeHalfCeil:
				up = !neg
			case RoundingModeHalfFloor:
				up = neg
			case RoundingModeHalfTrunc:
				up = false
			case RoundingModeHalfEven:
				digits := intPart + kept
				up = (digits[len(digits)-1]-'0')%2 == 1
			default: // RoundingModeHalfExpand
				up = true
			}
		}
	}
	if !up {
		return intPart, kept
	}

	// Increment the combined digit string by one unit in the last kept place.
	digits := []byte(intPart + kept)
	i := len(digits) - 1
	for ; i >= 0 && digits[i] == '9'; i-- {
		digits[i] = '0'
	}
	if i < 0 {
		digits = append([]byte{'1'}, digits...)
	} else {
		digits[i]++
	}
	split := len(digits) - decimals
	return string(digits[:split]), string(digits[split:])
}

func applySignAndGrouping(intPart, fracPart string, neg, isZero bool, options NumberOptions) string {
	// Insert comma grouping separators when enabled by UseGrouping.
	grouped := intPart
	shouldGroup := false
	switch options.UseGrouping {
	case GroupingAlways, GroupingAuto:
		shouldGroup = len(intPart) > 3
	case GroupingMin2:
		shouldGroup = len(intPart) > 4
	case GroupingNever:
		shouldGroup = false
	}
	if shouldGroup {
		grouped = insertCommas(intPart)
	}

	// Determine the sign prefix according to SignDisplay.
	prefix := ""
	switch options.SignDisplay {
	case SignDisplayNever:
		prefix = ""
	case SignDisplayAlways:
		if neg {
			prefix = "-"
		} else {
			prefix = "+"
		}
	case SignDisplayExceptZero:
		if !isZero {
			if neg {
				prefix = "-"
			} else {
				prefix = "+"
			}
		}
	case SignDisplayNegative:
		if neg && !isZero {
			prefix = "-"
		}
	default:
		if neg {
			prefix = "-"
		}
	}

	if fracPart != "" {
		return prefix + grouped + "." + fracPart
	}
	return prefix + grouped
}

func insertCommas(digits string) string {
	// Build grouped digits from left to right.
	var b strings.Builder
	rem := len(digits) % 3
	if rem == 0 {
		rem = 3
	}
	b.WriteString(digits[:rem])
	for i := rem; i < len(digits); i += 3 {
		b.WriteByte(',')
		b.WriteString(digits[i : i+3])
	}
	return b.String()
}

// Compare compares two HostStrings respecting CollatorOptions such as sensitivity,
// ignorePunctuation, numeric ordering, and caseFirst.
func (IcuLocale) Compare(a, b HostString, _ []string, options *CollatorOptions) (int, error) {
	// Normalize inputs according to collator options before comparing.
	sa := a.ToStringLossy()
	sb := b.ToStringLossy()
	if options == nil {
		return compareUTF16(a.ToUTF16(), b.ToUTF16()), nil
	}
	if options.IgnorePunctuation {
		sa = stripPunctuation(sa)
		sb = stripPunctuation(sb)
	}
	if options.Numeric != nil && *options.Numeric {
		return compareNumericStrings(sa, sb, options), nil
	}
	return compareWithSensitivity(sa, sb, options), nil
}

func stripPunctuation(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPunct(r) || unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

func compareWithSensitivity(a, b string, options *CollatorOptions) int {
	// Perform case-insensitive primary comparison first.
	la, lb := strings.ToLower(a), strings.ToLower(b)
	if la < lb {
		return -1
	}
	if la > lb {
		return 1
	}
	if options.Sensitivity != nil && (*options.Sensitivity == SensitivityBase || *options.Sensitivity == SensitivityAccent) {
		return 0
	}

	// Break ties by rune case, honoring CaseFirst when set.
	ra, rb := []rune(a), []rune(b)
	limit := min(len(ra), len(rb))
	for i := range limit {
		if ra[i] == rb[i] {
			continue
		}
		aUpper := unicode.IsUpper(ra[i])
		bUpper := unicode.IsUpper(rb[i])
		if aUpper != bUpper {
			if options.CaseFirst != nil && *options.CaseFirst == CaseFirstUpper {
				if aUpper {
					return -1
				}
				return 1
			}
			if aUpper {
				return 1
			}
			return -1
		}
		if ra[i] < rb[i] {
			return -1
		}
		return 1
	}
	return 0
}

func compareNumericStrings(a, b string, options *CollatorOptions) int {
	// Scan both strings, comparing digit runs numerically and non-digit runs textually.
	ia, ib := 0, 0
	for ia < len(a) && ib < len(b) {
		aDigit := a[ia] >= '0' && a[ia] <= '9'
		bDigit := b[ib] >= '0' && b[ib] <= '9'
		if aDigit && bDigit {
			ja, jb := ia, ib
			for ja < len(a) && a[ja] >= '0' && a[ja] <= '9' {
				ja++
			}
			for jb < len(b) && b[jb] >= '0' && b[jb] <= '9' {
				jb++
			}
			na := strings.TrimLeft(a[ia:ja], "0")
			nb := strings.TrimLeft(b[ib:jb], "0")
			if len(na) != len(nb) {
				if len(na) < len(nb) {
					return -1
				}
				return 1
			}
			if na != nb {
				if na < nb {
					return -1
				}
				return 1
			}
			ia, ib = ja, jb
			continue
		}
		// Compare whole runes so multi-byte characters are never split.
		_, sa := utf8.DecodeRuneInString(a[ia:])
		_, sb := utf8.DecodeRuneInString(b[ib:])
		if cmp := compareWithSensitivity(a[ia:ia+sa], b[ib:ib+sb], options); cmp != 0 {
			return cmp
		}
		ia += sa
		ib += sb
	}
	if ia < len(a) {
		return 1
	}
	if ib < len(b) {
		return -1
	}
	return 0
}

// ResolveLocaleProvider returns host when non-nil, or the default IcuLocale provider.
func ResolveLocaleProvider(host LocaleProvider) LocaleProvider {
	if host != nil {
		return host
	}
	return IcuLocale{}
}
