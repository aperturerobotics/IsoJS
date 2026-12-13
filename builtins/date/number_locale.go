package date

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/aperturerobotics/isojs/builtins/datelocale"
	"github.com/aperturerobotics/isojs/value"
)

// DefaultLocale is the BCP 47 tag used when no locale tag is supplied.
const DefaultLocale = "en-US"

// Numeric is an input to locale number formatting: either a float64 or a base-10 BigInt string.
type Numeric struct {
	IsBigInt  bool
	Num       float64
	BigDigits string
}

// NumericNumber wraps a float64 for locale number formatting.
func NumericNumber(x float64) Numeric { return Numeric{Num: x} }

// NumericBigInt wraps a base-10 BigInt digit string (optionally prefixed by '-') for locale number formatting.
func NumericBigInt(digits string) Numeric { return Numeric{IsBigInt: true, BigDigits: digits} }

// Grouping controls digit grouping in formatted numbers (Intl.NumberFormat useGrouping).
type Grouping uint8

const (
	// GroupingAuto groups digits as the locale prefers.
	GroupingAuto Grouping = iota
	// GroupingAlways groups digits whenever the integer part exceeds one group.
	GroupingAlways
	// GroupingMin2 groups digits only when at least two digits precede the first separator.
	GroupingMin2
	// GroupingNever disables digit grouping.
	GroupingNever
)

// RoundingMode selects one of the nine ECMAScript Intl.NumberFormat rounding modes.
type RoundingMode uint8

const (
	// RoundingCeil rounds toward positive infinity.
	RoundingCeil RoundingMode = iota
	// RoundingFloor rounds toward negative infinity.
	RoundingFloor
	// RoundingExpand rounds away from zero.
	RoundingExpand
	// RoundingTrunc rounds toward zero.
	RoundingTrunc
	// RoundingHalfCeil rounds to nearest, ties toward positive infinity.
	RoundingHalfCeil
	// RoundingHalfFloor rounds to nearest, ties toward negative infinity.
	RoundingHalfFloor
	// RoundingHalfExpand rounds to nearest, ties away from zero (the default).
	RoundingHalfExpand
	// RoundingHalfTrunc rounds to nearest, ties toward zero.
	RoundingHalfTrunc
	// RoundingHalfEven rounds to nearest, ties to the even neighbor.
	RoundingHalfEven
)

// RoundingType selects fraction-digit, significant-digit, or priority-based rounding.
type RoundingType uint8

const (
	// RoundingTypeFractionDigits rounds to minimum/maximumFractionDigits.
	RoundingTypeFractionDigits RoundingType = iota
	// RoundingTypeSignificantDigits rounds to minimum/maximumSignificantDigits.
	RoundingTypeSignificantDigits
	// RoundingTypeMorePrecision picks whichever of the two roundings keeps more precision.
	RoundingTypeMorePrecision
	// RoundingTypeLessPrecision picks whichever of the two roundings keeps less precision.
	RoundingTypeLessPrecision
)

// SignDisplay controls when a plus or minus sign is emitted.
type SignDisplay uint8

const (
	// SignDisplayAuto shows a sign for negative numbers, including negative zero.
	SignDisplayAuto SignDisplay = iota
	// SignDisplayNever never shows a sign.
	SignDisplayNever
	// SignDisplayAlways always shows a sign.
	SignDisplayAlways
	// SignDisplayExceptZero shows a sign for every non-zero number.
	SignDisplayExceptZero
	// SignDisplayNegative shows a sign for negative non-zero numbers only.
	SignDisplayNegative
)

// NumberOptions holds validated Intl.NumberFormat options for decimal formatting.
type NumberOptions struct {
	NumberingSystem          string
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

// PrimKind discriminates the kind of a converted Intl.NumberFormat option value.
type PrimKind uint8

const (
	// PrimNull is the null value.
	PrimNull PrimKind = iota
	// PrimBool is a boolean.
	PrimBool
	// PrimNum is a number.
	PrimNum
	// PrimStr is a string.
	PrimStr
	// PrimBig is a BigInt, held as its decimal text.
	PrimBig
	// PrimSym is a symbol.
	PrimSym
	// PrimObj is an object that stayed opaque after conversion, held as its string form.
	PrimObj
)

// Prim holds an option value after object-to-primitive conversion.
type Prim struct {
	Kind PrimKind
	Bool bool
	Num  float64
	Str  string
}

// Text implements ECMAScript ToString on a Prim.
func (p Prim) Text() (string, *LocaleError) {
	switch p.Kind {
	case PrimNull:
		return "null", nil
	case PrimBool:
		return strconv.FormatBool(p.Bool), nil
	case PrimNum:
		return NumToString(p.Num), nil
	case PrimStr, PrimBig, PrimObj:
		return p.Str, nil
	default:
		return "", NewTypeError("Cannot convert a symbol to a string")
	}
}

// Number implements ECMAScript ToNumber on a Prim.
func (p Prim) Number() (float64, *LocaleError) {
	switch p.Kind {
	case PrimNull:
		return 0, nil
	case PrimBool:
		if p.Bool {
			return 1, nil
		}
		return 0, nil
	case PrimNum:
		return p.Num, nil
	case PrimStr, PrimObj:
		return StrToNum(p.Str), nil
	case PrimBig:
		return 0, NewTypeError("Conversion from 'BigInt' to 'number' is not allowed.")
	default:
		return 0, NewTypeError("Cannot convert a symbol to a number")
	}
}

// Truthy implements ECMAScript ToBoolean on a Prim.
func (p Prim) Truthy() bool {
	switch p.Kind {
	case PrimNull:
		return false
	case PrimBool:
		return p.Bool
	case PrimNum:
		return p.Num != 0 && !math.IsNaN(p.Num)
	case PrimStr:
		return p.Str != ""
	case PrimBig:
		return p.Str != "0" && p.Str != "-0"
	default:
		return true
	}
}

// NumberOptionsNames lists the Intl.NumberFormat option names in ECMAScript read order.
var NumberOptionsNames = []string{
	"localeMatcher",
	"numberingSystem",
	"style",
	"currency",
	"currencyDisplay",
	"currencySign",
	"unit",
	"unitDisplay",
	"notation",
	"minimumIntegerDigits",
	"minimumFractionDigits",
	"maximumFractionDigits",
	"minimumSignificantDigits",
	"maximumSignificantDigits",
	"roundingIncrement",
	"roundingMode",
	"roundingPriority",
	"trailingZeroDisplay",
	"compactDisplay",
	"useGrouping",
	"signDisplay",
}

const (
	// numOptFirstNumeric and numOptLastNumeric bound the NumberOptionsNames indices read with the number hint.
	numOptFirstNumeric = 9
	numOptLastNumeric  = 14

	minIntDigitsMin      = 1
	minIntDigitsMax      = 21
	sigDigitsMin         = 1
	sigDigitsMax         = 21
	fracDigitsMin        = 0
	fracDigitsMax        = 100
	defaultMaxFracDigits = 3
	roundingIncMin       = 1
	roundingIncMax       = 5000
	currencyCodeLen      = 3
	unicodeTypeSubMin    = 3
	unicodeTypeSubMax    = 8
	defaultGroupSize     = 3
	indianSecondaryGroup = 2
	minusSignASCII       = "-"
	minusSignTypographic = "\u2212"
	infinitySymbol       = "\u221e"
	nanSymbol            = "NaN"
)

var (
	validStyles        = []string{"decimal", "percent", "currency", "unit"}
	validRoundingModes = []string{
		"ceil", "floor", "expand", "trunc",
		"halfCeil", "halfFloor", "halfExpand", "halfTrunc", "halfEven",
	}
	validIncrements = []uint16{
		1, 2, 5, 10, 20, 25, 50, 100, 200, 250, 500, 1000, 2000, 2500, 5000,
	}
	sanctionedUnits = map[string]struct{}{
		"acre": {}, "bit": {}, "byte": {}, "celsius": {}, "centimeter": {},
		"day": {}, "degree": {}, "fahrenheit": {}, "fluid-ounce": {}, "foot": {},
		"gallon": {}, "gigabit": {}, "gigabyte": {}, "gram": {}, "hectare": {},
		"hour": {}, "inch": {}, "kilobit": {}, "kilobyte": {}, "kilogram": {},
		"kilometer": {}, "liter": {}, "megabit": {}, "megabyte": {}, "meter": {},
		"microsecond": {}, "mile": {}, "mile-scandinavian": {}, "milliliter": {},
		"millimeter": {}, "millisecond": {}, "minute": {}, "month": {},
		"nanosecond": {}, "ounce": {}, "percent": {}, "petabyte": {}, "pound": {},
		"second": {}, "stone": {}, "terabit": {}, "terabyte": {}, "week": {},
		"yard": {}, "year": {},
	}
)

// IsNumericOption reports whether option index at in NumberOptionsNames converts with HintNumber.
func IsNumericOption(at int) bool {
	return at >= numOptFirstNumeric && at <= numOptLastNumeric
}

// NumberLocaleRequest holds the locale tags and option values read by a toLocaleString call.
// Options[i] is the value of NumberOptionsNames[i], or nil when the option was absent.
type NumberLocaleRequest struct {
	// Method names the calling built-in (e.g. "Number.prototype.toLocaleString") for error messages.
	Method  string
	Tags    []string
	Options []*Prim
}

// numberOptionIndex maps each Intl.NumberFormat option name to its index in NumberOptionsNames.
var numberOptionIndex = func() map[string]int {
	m := make(map[string]int, len(NumberOptionsNames))
	for i, name := range NumberOptionsNames {
		m[name] = i
	}
	return m
}()

// get returns the named option's value, or nil when it is absent.
func (r *NumberLocaleRequest) get(name string) *Prim {
	idx, ok := numberOptionIndex[name]
	if !ok || idx >= len(r.Options) {
		return nil
	}
	return r.Options[idx]
}

// getString implements GetOption for a string: one of allowed (if non-empty), or a RangeError with errMsg.
func (r *NumberLocaleRequest) getString(name string, allowed []string, errMsg string) (string, bool, *LocaleError) {
	val := r.get(name)
	if val == nil {
		return "", false, nil
	}
	text, err := val.Text()
	if err != nil {
		return "", false, err
	}
	if len(allowed) > 0 && !slices.Contains(allowed, text) {
		return "", false, NewRangeError(errMsg)
	}
	return text, true, nil
}

// getNumber implements GetNumberOption: an integer in [minVal, maxVal] (floored), or a RangeError.
func (r *NumberLocaleRequest) getNumber(name string, minVal, maxVal float64) (float64, bool, *LocaleError) {
	val := r.get(name)
	if val == nil {
		return 0, false, nil
	}
	n, err := val.Number()
	if err != nil {
		return 0, false, err
	}
	if math.IsNaN(n) || n < minVal || n > maxVal {
		return 0, false, NewRangeError(name + " is out of range")
	}
	return math.Floor(n), true, nil
}

// FallbackNumber formats input without locale data using its standard ToString form.
func FallbackNumber(input Numeric) string {
	if input.IsBigInt {
		return input.BigDigits
	}
	return NumToString(input.Num)
}

// ResolveNumberOptions validates request options in Intl.NumberFormat order, failing with the same
// error kinds and messages, and returns the resolved NumberOptions. Valid options this package cannot
// format (a style other than "decimal" or a notation other than "standard") are refused with a RangeError.
func ResolveNumberOptions(req *NumberLocaleRequest) (NumberOptions, *LocaleError) {
	// Validate localeMatcher, numberingSystem, style, currency, and unit options.
	if _, _, err := req.getString("localeMatcher", []string{"lookup", "best fit"},
		"localeMatcher must be either \"lookup\" or \"best fit\""); err != nil {
		return NumberOptions{}, err
	}
	numberingSystem, hasNu, err := req.getString("numberingSystem", nil, "")
	if err != nil {
		return NumberOptions{}, err
	}
	if hasNu && !wellFormedType(numberingSystem) {
		return NumberOptions{}, NewRangeError("numberingSystem is not a well-formed numbering system value")
	}

	style, hasStyle, err := req.getString("style", validStyles,
		"style must be either \"decimal\", \"percent\", \"currency\", or \"unit\"")
	if err != nil {
		return NumberOptions{}, err
	}
	if !hasStyle {
		style = "decimal"
	}

	currency, hasCurrency, err := req.getString("currency", nil, "")
	if err != nil {
		return NumberOptions{}, err
	}
	if hasCurrency && !(len(currency) == currencyCodeLen && isASCIIAlpha(currency)) {
		return NumberOptions{}, NewRangeError("currency is not a well-formed currency code")
	}
	if _, _, err := req.getString("currencyDisplay", []string{"code", "symbol", "narrowSymbol", "name"},
		"currencyDisplay must be either \"code\", \"symbol\", or \"name\""); err != nil {
		return NumberOptions{}, err
	}
	if _, _, err := req.getString("currencySign", []string{"standard", "accounting"},
		"currencySign must be either \"standard\" or \"accounting\""); err != nil {
		return NumberOptions{}, err
	}

	unit, hasUnit, err := req.getString("unit", nil, "")
	if err != nil {
		return NumberOptions{}, err
	}
	if hasUnit && !wellFormedUnit(unit) {
		return NumberOptions{}, NewRangeError("unit is not a well-formed unit identifier")
	}
	if _, _, err := req.getString("unitDisplay", []string{"short", "narrow", "long"},
		"unitDisplay must be either \"short\", \"narrow\", or \"long\""); err != nil {
		return NumberOptions{}, err
	}
	if style == "currency" && !hasCurrency {
		return NumberOptions{}, NewTypeError("currency must be a string")
	}
	if style == "unit" && !hasUnit {
		return NumberOptions{}, NewTypeError("unit must be a string")
	}

	notation, hasNotation, err := req.getString("notation", []string{"standard", "scientific", "engineering", "compact"},
		"notation must be either \"standard\", \"scientific\", \"engineering\", or \"compact\"")
	if err != nil {
		return NumberOptions{}, err
	}
	if !hasNotation {
		notation = "standard"
	}

	// SetNumberFormatDigitOptions, with the decimal style's defaults (0 and 3 fraction digits).
	minIntVal, hasMinInt, err := req.getNumber("minimumIntegerDigits", minIntDigitsMin, minIntDigitsMax)
	if err != nil {
		return NumberOptions{}, err
	}
	minInteger := uint8(minIntDigitsMin)
	if hasMinInt {
		minInteger = uint8(minIntVal)
	}

	incVal, hasInc, err := req.getNumber("roundingIncrement", roundingIncMin, roundingIncMax)
	if err != nil {
		return NumberOptions{}, err
	}
	increment := uint16(roundingIncMin)
	if hasInc {
		increment = uint16(incVal)
	}
	if !slices.Contains(validIncrements, increment) {
		return NumberOptions{}, NewRangeError(
			"roundingIncrement must be one of 1, 2, 5, 10, 20, 25, 50, 100, 200, 250, 500, 1000, 2000, 2500, 5000")
	}

	modeStr, hasMode, err := req.getString("roundingMode", validRoundingModes,
		"roundingMode must be either \"ceil\", \"floor\", \"expand\", \"trunc\", \"halfCeil\", \"halfFloor\", \"halfExpand\", \"halfTrunc\", or \"halfEven\"")
	if err != nil {
		return NumberOptions{}, err
	}
	if !hasMode {
		modeStr = "halfExpand"
	}

	priority, hasPriority, err := req.getString("roundingPriority", []string{"auto", "morePrecision", "lessPrecision"},
		"roundingPriority must be either \"auto\", \"morePrecision\", or \"lessPrecision\"")
	if err != nil {
		return NumberOptions{}, err
	}
	if !hasPriority {
		priority = "auto"
	}

	trailing, _, err := req.getString("trailingZeroDisplay", []string{"auto", "stripIfInteger"},
		"trailingZeroDisplay must be either \"auto\" or \"stripIfInteger\"")
	if err != nil {
		return NumberOptions{}, err
	}

	// Compute fraction and significant digit bounds and the rounding type.
	minFracDefault, maxFracDefault := uint8(fracDigitsMin), uint8(defaultMaxFracDigits)
	if increment != 1 {
		maxFracDefault = 0
	}
	hasSignificant := req.get("minimumSignificantDigits") != nil || req.get("maximumSignificantDigits") != nil
	hasFraction := req.get("minimumFractionDigits") != nil || req.get("maximumFractionDigits") != nil
	needSignificant := priority != "auto" || hasSignificant
	needFraction := priority != "auto" || !hasSignificant

	minSig, maxSig := uint8(sigDigitsMin), uint8(sigDigitsMax)
	if needSignificant && hasSignificant {
		minV, hasMinV, err := req.getNumber("minimumSignificantDigits", sigDigitsMin, sigDigitsMax)
		if err != nil {
			return NumberOptions{}, err
		}
		if !hasMinV {
			minV = sigDigitsMin
		}
		maxV, hasMaxV, err := req.getNumber("maximumSignificantDigits", minV, sigDigitsMax)
		if err != nil {
			return NumberOptions{}, err
		}
		if !hasMaxV {
			maxV = sigDigitsMax
		}
		minSig, maxSig = uint8(minV), uint8(maxV)
	}

	minFrac, maxFrac := minFracDefault, maxFracDefault
	if needFraction && hasFraction {
		minV, hasMinV, err := req.getNumber("minimumFractionDigits", fracDigitsMin, fracDigitsMax)
		if err != nil {
			return NumberOptions{}, err
		}
		maxV, hasMaxV, err := req.getNumber("maximumFractionDigits", fracDigitsMin, fracDigitsMax)
		if err != nil {
			return NumberOptions{}, err
		}
		switch {
		case !hasMinV && hasMaxV:
			minFrac = uint8(math.Min(float64(minFracDefault), maxV))
			maxFrac = uint8(maxV)
		case hasMinV && !hasMaxV:
			minFrac = uint8(minV)
			maxFrac = uint8(math.Max(float64(maxFracDefault), minV))
		case hasMinV && hasMaxV:
			if minV > maxV {
				return NumberOptions{}, NewRangeError("Computed minimumFractionDigits is larger than maximumFractionDigits")
			}
			minFrac, maxFrac = uint8(minV), uint8(maxV)
		}
	}

	roundingType := RoundingTypeFractionDigits
	switch {
	case priority == "morePrecision":
		roundingType = RoundingTypeMorePrecision
	case priority == "lessPrecision":
		roundingType = RoundingTypeLessPrecision
	case hasSignificant:
		roundingType = RoundingTypeSignificantDigits
	}

	if increment != 1 {
		if roundingType != RoundingTypeFractionDigits {
			return NumberOptions{}, NewTypeError("rounding type is not fraction-digits while roundingIncrement is specified")
		}
		if maxFrac != minFrac {
			return NumberOptions{}, NewRangeError(
				"maximumFractionDigits and minimumFractionDigits are different while roundingIncrement is specified")
		}
	}

	// Validate compactDisplay, useGrouping, and signDisplay.
	if _, _, err := req.getString("compactDisplay", []string{"short", "long"},
		"compactDisplay must be either \"short\" or \"long\""); err != nil {
		return NumberOptions{}, err
	}
	grouping, err := resolveGrouping(req.get("useGrouping"))
	if err != nil {
		return NumberOptions{}, err
	}
	signStr, _, err := req.getString("signDisplay", []string{"auto", "never", "always", "exceptZero", "negative"},
		"signDisplay must be either \"auto\", \"never\", \"always\", \"exceptZero\", or \"negative\"")
	if err != nil {
		return NumberOptions{}, err
	}

	// Refuse valid styles and notations that are not formatted here, rather than format them wrongly.
	if style != "decimal" {
		return NumberOptions{}, NewRangeError(fmt.Sprintf(
			"%s: style \"%s\" is not supported, only \"decimal\"; format the number yourself, e.g. with toFixed",
			req.Method, style))
	}
	if notation != "standard" {
		return NumberOptions{}, NewRangeError(fmt.Sprintf(
			"%s: notation \"%s\" is not supported, only \"standard\"", req.Method, notation))
	}

	return NumberOptions{
		NumberingSystem:          numberingSystem,
		MinimumIntegerDigits:     minInteger,
		MinimumFractionDigits:    minFrac,
		MaximumFractionDigits:    maxFrac,
		MinimumSignificantDigits: minSig,
		MaximumSignificantDigits: maxSig,
		RoundingType:             roundingType,
		RoundingIncrement:        increment,
		RoundingMode:             parseRoundingMode(modeStr),
		StripIfInteger:           trailing == "stripIfInteger",
		UseGrouping:              grouping,
		SignDisplay:              parseSignDisplay(signStr),
	}, nil
}

// resolveGrouping maps the useGrouping option: true is "always", falsy values disable grouping,
// and the strings "true", "false", "auto", "always", and "min2" select their strategies.
func resolveGrouping(val *Prim) (Grouping, *LocaleError) {
	switch {
	case val == nil:
		return GroupingAuto, nil
	case val.Kind == PrimBool && val.Bool:
		return GroupingAlways, nil
	case !val.Truthy():
		return GroupingNever, nil
	}
	text, err := val.Text()
	if err != nil {
		return GroupingAuto, err
	}
	switch text {
	case "true", "false", "auto":
		return GroupingAuto, nil
	case "always":
		return GroupingAlways, nil
	case "min2":
		return GroupingMin2, nil
	default:
		return GroupingAuto, NewRangeError("useGrouping must be either true, false, \"min2\", \"auto\", or \"always\"")
	}
}

func parseRoundingMode(s string) RoundingMode {
	switch s {
	case "ceil":
		return RoundingCeil
	case "floor":
		return RoundingFloor
	case "expand":
		return RoundingExpand
	case "trunc":
		return RoundingTrunc
	case "halfCeil":
		return RoundingHalfCeil
	case "halfFloor":
		return RoundingHalfFloor
	case "halfTrunc":
		return RoundingHalfTrunc
	case "halfEven":
		return RoundingHalfEven
	default:
		return RoundingHalfExpand
	}
}

func parseSignDisplay(s string) SignDisplay {
	switch s {
	case "never":
		return SignDisplayNever
	case "always":
		return SignDisplayAlways
	case "exceptZero":
		return SignDisplayExceptZero
	case "negative":
		return SignDisplayNegative
	default:
		return SignDisplayAuto
	}
}

// wellFormedType checks Unicode locale type syntax: subtags of 3 to 8 ASCII letters or digits joined by '-'.
func wellFormedType(value string) bool {
	for _, sub := range strings.Split(value, "-") {
		if len(sub) < unicodeTypeSubMin || len(sub) > unicodeTypeSubMax || !isASCIIAlnum(sub) {
			return false
		}
	}
	return true
}

// wellFormedUnit implements IsWellFormedUnitIdentifier: a sanctioned unit, or two joined by "-per-".
func wellFormedUnit(unit string) bool {
	if _, ok := sanctionedUnits[unit]; ok {
		return true
	}
	numerator, denominator, ok := strings.Cut(unit, "-per-")
	if !ok {
		return false
	}
	_, okNum := sanctionedUnits[numerator]
	_, okDen := sanctionedUnits[denominator]
	return okNum && okDen
}

// ---------- locale tags ----------

// localeOf validates every BCP 47 tag in tags via datelocale.LocaleOf and returns the first one,
// or DefaultLocale when tags is empty.
func localeOf(tags []string) (string, *LocaleError) {
	tag, err := datelocale.LocaleOf(tags)
	if err != nil {
		msg := err.Error()
		if varDe, ok := err.(*datelocale.DateError); ok {
			msg = varDe.Message
		}
		return "", NewRangeError(msg)
	}
	return tag, nil
}

func isASCIIAlpha(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i] | 0x20
		if c < 'a' || c > 'z' {
			return false
		}
	}
	return true
}

func isASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isASCIIAlnum(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9') && !isASCIIAlpha(s[i:i+1]) {
			return false
		}
	}
	return true
}

// ---------- locale symbols and numbering systems ----------

// localeSymbols defines separators, signs, and grouping sizes for a locale.
type localeSymbols struct {
	decimal   string
	group     string
	minus     string
	primary   int
	secondary int
	minGroup  int
}

// localeSymbolsFor returns the CLDR decimal conventions for tag's language and region.
func localeSymbolsFor(tag string) localeSymbols {
	lower := strings.ToLower(tag)
	parts := strings.Split(lower, "-")
	lang := parts[0]
	region := ""
	for _, p := range parts[1:] {
		if len(p) == 1 {
			break
		}
		if len(p) == 2 && isASCIIAlpha(p) {
			region = p
			break
		}
	}

	sym := localeSymbols{
		decimal: ".", group: ",", minus: minusSignASCII,
		primary: defaultGroupSize, secondary: defaultGroupSize, minGroup: 1,
	}
	switch lang {
	case "de":
		sym.decimal, sym.group = ",", "."
		switch region {
		case "ch", "li":
			sym.decimal, sym.group = ".", "\u2019"
		case "at":
			sym.group = "\u00a0"
		}
	case "nl", "da", "el", "tr", "vi", "id", "it":
		sym.decimal, sym.group = ",", "."
	case "es":
		sym.decimal, sym.group = ",", "."
		if region == "mx" || region == "us" {
			sym.decimal, sym.group = ".", ","
		} else {
			sym.minGroup = 2
		}
	case "fr":
		sym.decimal, sym.group = ",", "\u202f"
	case "ru", "pl", "cs", "uk":
		sym.decimal, sym.group = ",", "\u00a0"
		if lang == "pl" {
			sym.minGroup = 2
		}
	case "sv", "fi", "nb", "no", "nn":
		sym.decimal, sym.group, sym.minus = ",", "\u00a0", minusSignTypographic
	case "pt":
		sym.decimal, sym.group = ",", "."
		if region == "pt" {
			sym.group = "\u00a0"
			sym.minGroup = 2
		}
	case "hi", "bn":
		sym.secondary = indianSecondaryGroup
	case "en":
		if region == "in" {
			sym.secondary = indianSecondaryGroup
		}
	}
	return sym
}

// extractLocaleNu returns the value of a Unicode extension "-u-nu-<system>" in tag, if present.
func extractLocaleNu(tag string) string {
	parts := strings.Split(strings.ToLower(tag), "-")
	inUnicodeExt := false
	for i := 1; i < len(parts); i++ {
		p := parts[i]
		if len(p) == 1 {
			inUnicodeExt = p == "u"
			continue
		}
		if inUnicodeExt && p == "nu" && i+1 < len(parts) {
			return parts[i+1]
		}
	}
	return ""
}

var digitZeroBySystem = map[string]rune{
	"latn":     '0',
	"arab":     '\u0660',
	"arabext":  '\u06f0',
	"beng":     '\u09e6',
	"deva":     '\u0966',
	"gujr":     '\u0ae6',
	"guru":     '\u0a66',
	"knda":     '\u0ce6',
	"mlym":     '\u0d66',
	"orya":     '\u0b66',
	"tamldec":  '\u0be6',
	"telu":     '\u0c66',
	"thai":     '\u0e50',
	"tibt":     '\u0f20',
	"fullwide": '\uff10',
}

// digitZeroFor returns the code point for digit zero in a supported decimal numbering system.
func digitZeroFor(nu string) (rune, bool) {
	z, ok := digitZeroBySystem[strings.ToLower(nu)]
	return z, ok
}

// localeDefaultNu returns the CLDR default numbering system of tag's language when it is not Latin digits.
func localeDefaultNu(tag string) string {
	lang, _, _ := strings.Cut(strings.ToLower(tag), "-")
	if lang == "bn" {
		return "beng"
	}
	return ""
}

// resolveDigitZero picks the numbering system: the option wins over the locale's "-u-nu-", which wins
// over the locale's default; one without digit data falls back to the next candidate and finally to
// Latin digits.
func resolveDigitZero(optionNu, tag string) rune {
	for _, candidate := range []string{optionNu, extractLocaleNu(tag), localeDefaultNu(tag)} {
		if zero, ok := digitZeroFor(candidate); ok {
			return zero
		}
	}
	return '0'
}

// transliterateDigits maps ASCII digits in s onto the numbering system whose zero is zero.
func transliterateDigits(s string, zero rune) string {
	if zero == '0' {
		return s
	}
	var sb strings.Builder
	sb.Grow(len(s) * 3)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= '0' && c <= '9' {
			sb.WriteRune(zero + rune(c-'0'))
		} else {
			sb.WriteByte(c)
		}
	}
	return sb.String()
}

// ---------- exact decimal rounding ----------

// bigDecimal is an exact decimal value (-1)^negative * coef * 10^exp with coef >= 0.
type bigDecimal struct {
	negative bool
	coef     *big.Int
	exp      int
}

var (
	bigOne = big.NewInt(1)
	bigTen = big.NewInt(10)
)

func (d bigDecimal) clone() bigDecimal {
	return bigDecimal{negative: d.negative, coef: new(big.Int).Set(d.coef), exp: d.exp}
}

func (d bigDecimal) isZero() bool {
	return d.coef.Sign() == 0
}

// parseBigDecimal parses a plain decimal string: optional sign, digits, optional fraction.
func parseBigDecimal(s string) (bigDecimal, bool) {
	neg := false
	if s != "" && (s[0] == '-' || s[0] == '+') {
		neg = s[0] == '-'
		s = s[1:]
	}
	exp := 0
	if dot := strings.IndexByte(s, '.'); dot >= 0 {
		exp = -(len(s) - dot - 1)
		s = s[:dot] + s[dot+1:]
	}
	if s == "" || !isASCIIDigits(s) {
		return bigDecimal{}, false
	}
	coef, _ := new(big.Int).SetString(s, 10)
	return bigDecimal{negative: neg, coef: coef, exp: exp}, true
}

func pow10Big(n int) *big.Int {
	return new(big.Int).Exp(bigTen, big.NewInt(int64(n)), nil)
}

// roundToStep rounds d to a multiple of step * 10^targetExp using mode.
func roundToStep(d bigDecimal, targetExp int, step uint16, mode RoundingMode) bigDecimal {
	out := d.clone()
	if out.exp > targetExp {
		out.coef.Mul(out.coef, pow10Big(out.exp-targetExp))
		out.exp = targetExp
	}
	divisor := pow10Big(targetExp - out.exp)
	divisor.Mul(divisor, big.NewInt(int64(step)))
	if divisor.Cmp(bigOne) == 0 {
		return out
	}
	q, r := new(big.Int).QuoRem(out.coef, divisor, new(big.Int))
	if shouldRoundUp(q, r, divisor, out.negative, mode) {
		q.Add(q, bigOne)
	}
	q.Mul(q, big.NewInt(int64(step)))
	out.coef = q
	out.exp = targetExp
	return out
}

// shouldRoundUp reports whether to increment the magnitude |q| given remainder r >= 0 and divisor d > 0.
func shouldRoundUp(q, r, d *big.Int, negative bool, mode RoundingMode) bool {
	if r.Sign() == 0 {
		return false
	}
	switch mode {
	case RoundingTrunc:
		return false
	case RoundingExpand:
		return true
	case RoundingCeil:
		return !negative
	case RoundingFloor:
		return negative
	}

	cmp := new(big.Int).Lsh(r, 1).Cmp(d)
	if cmp != 0 {
		return cmp > 0
	}
	switch mode {
	case RoundingHalfTrunc:
		return false
	case RoundingHalfCeil:
		return !negative
	case RoundingHalfFloor:
		return negative
	case RoundingHalfEven:
		return q.Bit(0) == 1
	default:
		return true
	}
}

// trimTrailingZeros removes trailing fractional zeros, never moving exp above zero.
func (d *bigDecimal) trimTrailingZeros() {
	if d.isZero() {
		if d.exp < 0 {
			d.exp = 0
		}
		return
	}
	q, r := new(big.Int), new(big.Int)
	for d.exp < 0 {
		q.QuoRem(d.coef, bigTen, r)
		if r.Sign() != 0 {
			break
		}
		d.coef.Set(q)
		d.exp++
	}
}

// padEnd ensures d.exp <= targetExp by appending zeros.
func (d *bigDecimal) padEnd(targetExp int) {
	if d.exp > targetExp {
		d.coef.Mul(d.coef, pow10Big(d.exp-targetExp))
		d.exp = targetExp
	}
}

// nonzeroMagnitudeStart returns the power of ten of the most significant digit (0 for zero).
func (d bigDecimal) nonzeroMagnitudeStart() int {
	if d.isZero() {
		return 0
	}
	return len(d.coef.String()) - 1 + d.exp
}

// roundFraction implements ToRawFixed: round to maximumFractionDigits by the increment, then pad to
// minimumFractionDigits.
func roundFraction(d bigDecimal, opts *NumberOptions) bigDecimal {
	increment := opts.RoundingIncrement
	if increment == 0 {
		increment = 1
	}
	rounded := roundToStep(d, -int(opts.MaximumFractionDigits), increment, opts.RoundingMode)
	rounded.trimTrailingZeros()
	rounded.padEnd(-int(opts.MinimumFractionDigits))
	return rounded
}

// roundSignificant implements ToRawPrecision, also returning the magnitude of the rounding's last digit.
func roundSignificant(d bigDecimal, opts *NumberOptions) (bigDecimal, int) {
	minSig, maxSig := int(opts.MinimumSignificantDigits), int(opts.MaximumSignificantDigits)
	start := d.nonzeroMagnitudeStart()
	rounded := roundToStep(d, start-maxSig+1, 1, opts.RoundingMode)
	start = rounded.nonzeroMagnitudeStart()
	rounded.trimTrailingZeros()
	rounded.padEnd(start - minSig + 1)
	return rounded, start - maxSig + 1
}

// roundDecimal rounds as FormatNumericToString does: by fraction digits, significant digits, or
// whichever of the two is more or less precise.
func roundDecimal(d bigDecimal, opts *NumberOptions) bigDecimal {
	switch opts.RoundingType {
	case RoundingTypeFractionDigits:
		return roundFraction(d, opts)
	case RoundingTypeSignificantDigits:
		res, _ := roundSignificant(d, opts)
		return res
	default:
		sig, magnitude := roundSignificant(d, opts)
		frac := roundFraction(d, opts)
		significantFirst := magnitude <= -int(opts.MaximumFractionDigits)
		if significantFirst == (opts.RoundingType == RoundingTypeMorePrecision) {
			return sig
		}
		return frac
	}
}

// signPrefix returns the sign shown for a value under display, using minus as the minus sign.
func signPrefix(negative, isZero bool, display SignDisplay, minus string) string {
	switch display {
	case SignDisplayNever:
		return ""
	case SignDisplayAlways:
		if negative {
			return minus
		}
		return "+"
	case SignDisplayExceptZero:
		switch {
		case isZero:
			return ""
		case negative:
			return minus
		default:
			return "+"
		}
	case SignDisplayNegative:
		if negative && !isZero {
			return minus
		}
		return ""
	default:
		if negative {
			return minus
		}
		return ""
	}
}

// applyGrouping inserts group separators into the integer digits per the locale and strategy.
func applyGrouping(intPart string, sym localeSymbols, mode Grouping) string {
	n := len(intPart)
	if mode == GroupingNever || n <= sym.primary {
		return intPart
	}
	minDigits := sym.primary + 1
	if mode == GroupingMin2 || (mode == GroupingAuto && sym.minGroup >= 2) {
		minDigits = sym.primary + 2
	}
	if n < minDigits {
		return intPart
	}

	var groups []string
	end := n
	width := sym.primary
	for end > width {
		groups = append(groups, intPart[end-width:end])
		end -= width
		width = sym.secondary
	}
	groups = append(groups, intPart[:end])
	slices.Reverse(groups)
	return strings.Join(groups, sym.group)
}

// FormatNumber formats input for the first valid locale tag (en-US when none is valid) with the
// resolved options, as a LocaleProvider's FormatNumber does. NaN and infinities render as "NaN" and
// "\u221e" in every locale.
func FormatNumber(input Numeric, tags []string, opts *NumberOptions) (string, error) {
	tag, lerr := localeOf(tags)
	if lerr != nil {
		tag = DefaultLocale
	}
	sym := localeSymbolsFor(tag)
	zero := resolveDigitZero(opts.NumberingSystem, tag)

	if !input.IsBigInt {
		if math.IsNaN(input.Num) {
			if opts.SignDisplay == SignDisplayAlways {
				return "+" + nanSymbol, nil
			}
			return nanSymbol, nil
		}
		if math.IsInf(input.Num, 0) {
			return signPrefix(input.Num < 0, false, opts.SignDisplay, sym.minus) + infinitySymbol, nil
		}
	}

	// Write a finite double as its shortest round-trip decimal without an exponent.
	var raw string
	if input.IsBigInt {
		raw = input.BigDigits
	} else {
		raw = strconv.FormatFloat(input.Num, 'f', -1, 64)
	}
	dec, ok := parseBigDecimal(raw)
	if !ok {
		return raw, nil
	}
	dec = roundDecimal(dec, opts)

	// Split into integer and fraction digits, then apply stripIfInteger and minimumIntegerDigits.
	var intPart, fracPart string
	digits := dec.coef.String()
	if dec.exp >= 0 {
		intPart = digits + strings.Repeat("0", dec.exp)
		if dec.isZero() {
			intPart = "0"
		}
	} else {
		scale := -dec.exp
		if len(digits) <= scale {
			intPart = "0"
			fracPart = strings.Repeat("0", scale-len(digits)) + digits
		} else {
			intPart = digits[:len(digits)-scale]
			fracPart = digits[len(digits)-scale:]
		}
	}
	if opts.StripIfInteger && strings.Trim(fracPart, "0") == "" {
		fracPart = ""
	}
	if minInt := int(opts.MinimumIntegerDigits); len(intPart) < minInt {
		intPart = strings.Repeat("0", minInt-len(intPart)) + intPart
	}

	out := signPrefix(dec.negative, dec.isZero(), opts.SignDisplay, sym.minus) +
		transliterateDigits(applyGrouping(intPart, sym, opts.UseGrouping), zero)
	if fracPart != "" {
		out += sym.decimal + transliterateDigits(fracPart, zero)
	}
	return out, nil
}

// NumberToLocaleString implements Number.prototype.toLocaleString and BigInt.prototype.toLocaleString once
// the receiver is checked. Without a LocaleProvider the arguments are ignored and the number's ToString is
// returned. Otherwise null locales or options throw a TypeError, the locale list and Intl.NumberFormat options
// are read through ReadLocaleArgs, validated, and formatted by the provider; method names the caller for
// error messages.
func NumberToLocaleString(vm VM, input Numeric, args []Value, method string) (Value, error) {
	provider := vm.Locale()
	if provider == nil {
		return vm.StringVal(FallbackNumber(input)), nil
	}
	locales := argAt(args, 0)
	options := argAt(args, 1)
	if locales.Kind == KindNull || options.Kind == KindNull {
		return UndefValue(), vm.TypeError("Cannot convert undefined or null to object.")
	}
	val, err := numberLocaleRead(vm, provider, input, locales, options, method)
	return vm.FinishConversion(val, err)
}

// numberLocaleRead reads, resolves, and formats the toLocaleString arguments through provider.
func numberLocaleRead(
	vm VM,
	provider LocaleProvider,
	input Numeric,
	locales, options Value,
	method string,
) (Value, error) {
	parsed, err := ReadLocaleArgs(vm, locales, options, NumberOptionsNames, -1, IsNumericOption)
	if err != nil {
		return UndefValue(), err
	}
	primOpts := make([]*Prim, len(NumberOptionsNames))
	for _, entry := range parsed.Options {
		prim, err := primOf(vm, entry.Value)
		if err != nil {
			return UndefValue(), err
		}
		primOpts[entry.Index] = prim
	}

	req := NumberLocaleRequest{Method: method, Tags: parsed.Tags, Options: primOpts}
	if _, lerr := localeOf(req.Tags); lerr != nil {
		return UndefValue(), localeErrorToVM(vm, lerr)
	}
	resolved, lerr := ResolveNumberOptions(&req)
	if lerr != nil {
		return UndefValue(), localeErrorToVM(vm, lerr)
	}
	formatted, err := provider.FormatNumber(input, req.Tags, &resolved)
	if err != nil {
		var le *LocaleError
		if errors.As(err, &le) {
			return UndefValue(), localeErrorToVM(vm, le)
		}
		return UndefValue(), vm.RangeError(err.Error())
	}
	return vm.StringVal(formatted), nil
}

// primOf converts a read option value into a Prim; objects that stayed opaque are read by their string form.
func primOf(vm VM, v Value) (*Prim, error) {
	switch v.Kind {
	case KindUndef, KindUninit:
		return nil, nil
	case KindNull:
		return &Prim{Kind: PrimNull}, nil
	case KindBool:
		return &Prim{Kind: PrimBool, Bool: v.Bool}, nil
	case KindNum:
		return &Prim{Kind: PrimNum, Num: v.Num}, nil
	case KindStr:
		return &Prim{Kind: PrimStr, Str: v.Str}, nil
	case KindBig:
		return &Prim{Kind: PrimBig, Str: vm.BigText(v)}, nil
	case KindSym:
		return &Prim{Kind: PrimSym}, nil
	default:
		s, err := vm.StringOf(v)
		if err != nil {
			return nil, err
		}
		return &Prim{Kind: PrimObj, Str: s}, nil
	}
}

// localeErrorToVM converts a LocaleError into the VM's TypeError or RangeError.
func localeErrorToVM(vm VM, err *LocaleError) error {
	if err.Kind == LocaleTypeError {
		return vm.TypeError(err.Message)
	}
	return vm.RangeError(err.Message)
}

// ---------- number/string conversion ----------

// NumToString formats a float64 using ECMAScript Number::toString (radix 10) rules.
func NumToString(n float64) string {
	return value.NumToString(n)
}

// StrToNum parses a string using ECMAScript StringToNumber rules.
func StrToNum(s string) float64 {
	return value.StrToNum(s)
}
