// Package datelocale implements ECMA-402 locale tag validation, Intl.DateTimeFormat
// option resolution, and locale-aware date/time formatting for Date.prototype.toLocale*String.
package datelocale

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// DefaultLocale is the host default BCP 47 locale tag when none is supplied.
const DefaultLocale = "en-US"

// maxTimeClipMs is the ECMAScript TimeClip bound (±8.64e15 ms).
const maxTimeClipMs = 8.64e15

// maxEpochSecs is the clamped epoch-second bound (±8.64e12 s).
const maxEpochSecs = 8.64e12

// minFractionalDigits and maxFractionalDigits bound fractionalSecondDigits.
const (
	minFractionalDigits = 1
	maxFractionalDigits = 3
)

// ErrorKind classifies a DateError by its JavaScript error constructor.
type ErrorKind uint8

const (
	// ErrRange corresponds to a JavaScript RangeError.
	ErrRange ErrorKind = iota
	// ErrType corresponds to a JavaScript TypeError.
	ErrType
)

// DateError represents a RangeError or TypeError raised during locale or option resolution.
type DateError struct {
	// Kind says whether the error is a RangeError or a TypeError.
	Kind ErrorKind
	// Message is the error description.
	Message string
}

// Error implements the error interface.
func (e *DateError) Error() string {
	if e.Kind == ErrType {
		return "TypeError: " + e.Message
	}
	return "RangeError: " + e.Message
}

func rangeErr(msg string) *DateError { return &DateError{Kind: ErrRange, Message: msg} }
func typeErr(msg string) *DateError  { return &DateError{Kind: ErrType, Message: msg} }

// DateKind identifies which Date.prototype.toLocale*String method was called.
type DateKind uint8

const (
	// KindDateTime is for toLocaleString, which formats the date and the time.
	KindDateTime DateKind = iota
	// KindDate is for toLocaleDateString, which formats the date.
	KindDate
	// KindTime is for toLocaleTimeString, which formats the time.
	KindTime
)

// Width represents narrow, short, or long display widths.
type Width uint8

const (
	// WidthNarrow is the narrow width.
	WidthNarrow Width = iota + 1
	// WidthShort is the short width.
	WidthShort
	// WidthLong is the long width.
	WidthLong
)

// Digits represents 2-digit or numeric formatting.
type Digits uint8

const (
	// DigitsTwoDigit is the two-digit form.
	DigitsTwoDigit Digits = iota + 1
	// DigitsNumeric is the numeric form.
	DigitsNumeric
)

// Month represents month display options.
type Month uint8

const (
	// MonthTwoDigit is the two-digit form.
	MonthTwoDigit Month = iota + 1
	// MonthNumeric is the numeric form.
	MonthNumeric
	// MonthNarrow is the narrow name.
	MonthNarrow
	// MonthShort is the short name.
	MonthShort
	// MonthLong is the long name.
	MonthLong
)

// HourCycle represents ECMA-402 hour cycle modes.
type HourCycle uint8

const (
	// HourCycleH11 is the h11 cycle.
	HourCycleH11 HourCycle = iota + 1
	// HourCycleH12 is the h12 cycle.
	HourCycleH12
	// HourCycleH23 is the h23 cycle.
	HourCycleH23
	// HourCycleH24 is the h24 cycle.
	HourCycleH24
)

// Style represents dateStyle and timeStyle presets.
type Style uint8

const (
	// StyleFull is the full style.
	StyleFull Style = iota + 1
	// StyleLong is the long style.
	StyleLong
	// StyleMedium is the medium style.
	StyleMedium
	// StyleShort is the short style.
	StyleShort
)

// TimeZoneName represents timeZoneName display formats.
type TimeZoneName uint8

const (
	// TZShort is the short zone name.
	TZShort TimeZoneName = iota + 1
	// TZLong is the long zone name.
	TZLong
	// TZShortOffset is the short offset form.
	TZShortOffset
	// TZLongOffset is the long offset form.
	TZLongOffset
	// TZShortGeneric is the short generic name.
	TZShortGeneric
	// TZLongGeneric is the long generic name.
	TZLongGeneric
)

// Resolve validates locale tags, hourCycle, timeZone, and options for instant t
// (milliseconds since the Unix epoch) in Intl.DateTimeFormat order. It returns
// (nil, nil) for a non-finite Date (which formats as "Invalid Date") after
// validating locale, hourCycle, and timeZone.
func Resolve(t float64, request *Request, zoneData bool) (*DateOptions, error) {
	// Validate locale tags, hour cycle, and time zone before checking date validity.
	if _, err := LocaleOf(request.Tags); err != nil {
		return nil, err
	}
	o := &request.Options
	hc, err := resolveHourCycle(o)
	if err != nil {
		return nil, err
	}
	if zoneData && o.TimeZone != nil {
		if _, err := parseTimeZone(*o.TimeZone); err != nil {
			return nil, rangeErr(fmt.Sprintf("invalid time zone: %s", *o.TimeZone))
		}
	}

	// Non-finite dates produce "Invalid Date" after header option validation succeeds.
	if math.IsNaN(t) || math.IsInf(t, 0) {
		return nil, nil
	}

	// Copy the request kind and the validated zone and clock options into the
	// resolved options.
	resolved := &DateOptions{
		Kind:      request.Kind,
		Calendar:  cloneStr(o.Calendar),
		Hour12:    cloneBool(o.Hour12),
		HourCycle: hc,
		TimeZone:  cloneStr(o.TimeZone),
	}

	// Resolve either dateStyle/timeStyle presets or individual component fields.
	usedStyle, err := resolveStyles(request, resolved)
	if err != nil {
		return nil, err
	}
	if !usedStyle {
		if err := resolveFields(request, resolved); err != nil {
			return nil, err
		}
	}
	return resolved, nil
}

// LocaleOf validates every BCP 47 tag in tags and returns the first valid tag,
// or DefaultLocale ("en-US") when tags is empty.
func LocaleOf(tags []string) (string, error) {
	// Validate all tags in order and keep the first valid one.
	var first string
	for _, tag := range tags {
		if !isValidBCP47(tag) {
			return "", rangeErr(fmt.Sprintf("invalid language tag: %s", tag))
		}
		if first == "" {
			first = tag
		}
	}
	if first == "" {
		return DefaultLocale, nil
	}
	return first, nil
}

// isValidBCP47 checks structural validity of a BCP 47 Unicode locale identifier.
func isValidBCP47(tag string) bool {
	// Reject empty tags or leading/trailing hyphens.
	if len(tag) == 0 || strings.HasPrefix(tag, "-") || strings.HasSuffix(tag, "-") {
		return false
	}
	parts := strings.Split(tag, "-")

	// ICU4X accepts only the 2-3 letter form of the language subtag.
	if !isLanguageSubtag(parts[0]) {
		return false
	}
	idx := 1

	// Consume optional script (4 alpha) and region (2 alpha or 3 digit) subtags.
	if idx < len(parts) && len(parts[idx]) == 4 && isASCIIAlpha(parts[idx]) {
		idx++
	}
	if idx < len(parts) && isRegionSubtag(parts[idx]) {
		idx++
	}

	// Consume optional unique variant subtags.
	seenVariants := make(map[string]struct{})
	for idx < len(parts) && isVariantSubtag(parts[idx]) {
		low := strings.ToLower(parts[idx])
		if _, dup := seenVariants[low]; dup {
			return false
		}
		seenVariants[low] = struct{}{}
		idx++
	}

	// Validate optional extension and private-use sequences.
	return validateExtensions(parts[idx:])
}

func validateExtensions(parts []string) bool {
	// Walk singleton-prefixed extensions as ICU4X's locale parser does,
	// rejecting duplicate singletons and malformed extension bodies.
	seen := make(map[byte]struct{})
	for idx := 0; idx < len(parts); {
		seg := parts[idx]
		if len(seg) != 1 || !isASCIIAlnum(seg) {
			return false
		}
		singleton := toLowerASCII(seg[0])
		idx++
		if singleton == 'x' {
			return validatePrivateUse(parts[idx:])
		}
		if _, dup := seen[singleton]; dup {
			return false
		}
		seen[singleton] = struct{}{}
		var ok bool
		switch singleton {
		case 'u':
			idx, ok = parseUnicodeExtension(parts, idx)
		case 't':
			idx, ok = parseTransformExtension(parts, idx)
		default:
			idx, ok = parseOtherExtension(parts, idx)
		}
		if !ok {
			return false
		}
	}
	return true
}

// parseUnicodeExtension consumes a -u- body: attributes (3-8 alnum) followed
// by keywords, each a key (alnum then alpha) with optional 3-8 alnum values.
// At least one attribute or keyword is required.
func parseUnicodeExtension(parts []string, idx int) (int, bool) {
	// Take the attribute subtags, then require each following subtag to be a key
	// or a value that follows a key.
	start := idx
	for idx < len(parts) && len(parts[idx]) >= 3 && len(parts[idx]) <= 8 && isASCIIAlnum(parts[idx]) {
		idx++
	}
	found := idx > start
	inKeyword := false
	for idx < len(parts) {
		p := parts[idx]
		switch {
		case len(p) == 2:
			if !isUnicodeKey(p) {
				return idx, false
			}
			found = true
			inKeyword = true
		case inKeyword && len(p) >= 3 && len(p) <= 8 && isASCIIAlnum(p):
			// A keyword value subtag.
		default:
			return idx, found
		}
		idx++
	}
	return idx, found
}

// parseTransformExtension consumes a -t- body: an optional source language
// identifier followed by fields, each a key (alpha then digit) with at least
// one 3-8 alnum value. A language or at least one field is required.
func parseTransformExtension(parts []string, idx int) (int, bool) {
	// Take the optional source language identifier, then read the key and value
	// subtags of the fields.
	hasLang := false
	if idx < len(parts) && isLanguageSubtag(parts[idx]) {
		hasLang = true
		var ok bool
		if idx, ok = parsePartialLangID(parts, idx); !ok {
			return idx, false
		}
	}
	hasFields, inKey, hasValue := false, false, false
	for idx < len(parts) {
		p := parts[idx]
		if inKey {
			if len(p) >= 3 && len(p) <= 8 && isASCIIAlnum(p) {
				hasValue = true
				idx++
				continue
			}
			if !hasValue {
				return idx, false
			}
			hasFields, inKey, hasValue = true, false, false
			continue
		}
		if !isTransformKey(p) {
			break
		}
		inKey = true
		idx++
	}
	if inKey {
		if !hasValue {
			return idx, false
		}
		hasFields = true
	}
	return idx, hasLang || hasFields
}

// parsePartialLangID consumes a language identifier inside a -t- extension,
// stopping at the first subtag that cannot continue it.
func parsePartialLangID(parts []string, idx int) (int, bool) {
	// Skip the first subtag, then accept script, region, and variant subtags in
	// order, rejecting a repeated variant.
	idx++
	const (
		posScript = iota
		posRegion
		posVariant
	)
	pos := posScript
	seen := make(map[string]struct{})
	for ; idx < len(parts); idx++ {
		p := parts[idx]
		switch {
		case len(p) == 1:
			return idx, true
		case pos == posScript && len(p) == 4 && isASCIIAlpha(p):
			pos = posRegion
		case pos <= posRegion && isRegionSubtag(p):
			pos = posVariant
		case isVariantSubtag(p):
			low := strings.ToLower(p)
			if _, dup := seen[low]; dup {
				return idx, false
			}
			seen[low] = struct{}{}
			pos = posVariant
		default:
			return idx, true
		}
	}
	return idx, true
}

// parseOtherExtension consumes the 2-8 byte subtags of any other singleton
// extension; at least one of them must be alphanumeric.
func parseOtherExtension(parts []string, idx int) (int, bool) {
	keys := 0
	for idx < len(parts) && len(parts[idx]) >= 2 && len(parts[idx]) <= 8 {
		if isASCIIAlnum(parts[idx]) {
			keys++
		}
		idx++
	}
	return idx, keys > 0
}

func isLanguageSubtag(s string) bool {
	return (len(s) == 2 || len(s) == 3) && isASCIIAlpha(s)
}

func isRegionSubtag(s string) bool {
	return (len(s) == 2 && isASCIIAlpha(s)) || (len(s) == 3 && isASCIIDigit(s))
}

func isUnicodeKey(s string) bool {
	return len(s) == 2 && isASCIIAlnum(s[:1]) && isASCIIAlpha(s[1:])
}

func isTransformKey(s string) bool {
	return len(s) == 2 && isASCIIAlpha(s[:1]) && isASCIIDigit(s[1:])
}

func validatePrivateUse(parts []string) bool {
	if len(parts) == 0 {
		return false
	}
	for _, p := range parts {
		if len(p) < 1 || len(p) > 8 || !isASCIIAlnum(p) {
			return false
		}
	}
	return true
}

func toLowerASCII(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

func isVariantSubtag(s string) bool {
	if len(s) >= 5 && len(s) <= 8 && isASCIIAlnum(s) {
		return true
	}
	return len(s) == 4 && s[0] >= '0' && s[0] <= '9' && isASCIIAlnum(s)
}

func isASCIIAlpha(s string) bool {
	if len(s) == 0 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) {
			return false
		}
	}
	return true
}

func isASCIIDigit(s string) bool {
	if len(s) == 0 {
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
	if len(s) == 0 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}

func resolveHourCycle(o *Options) (HourCycle, error) {
	// hour12 takes precedence over hourCycle, so skip hourCycle validation when hour12 is set.
	if o.Hour12 != nil || o.HourCycle == nil {
		return 0, nil
	}
	switch *o.HourCycle {
	case "h11":
		return HourCycleH11, nil
	case "h12":
		return HourCycleH12, nil
	case "h23":
		return HourCycleH23, nil
	case "h24":
		return HourCycleH24, nil
	default:
		return 0, rangeErr("hourCycle must be \"h11\", \"h12\", \"h23\", or \"h24\"")
	}
}

func parseWidth(val *string, key string) (Width, error) {
	if val == nil {
		return 0, nil
	}
	switch *val {
	case "narrow":
		return WidthNarrow, nil
	case "short":
		return WidthShort, nil
	case "long":
		return WidthLong, nil
	default:
		return 0, rangeErr(fmt.Sprintf("%s must be \"narrow\", \"short\", or \"long\"", key))
	}
}

func parseDigits(val *string, key string) (Digits, error) {
	if val == nil {
		return 0, nil
	}
	switch *val {
	case "2-digit":
		return DigitsTwoDigit, nil
	case "numeric":
		return DigitsNumeric, nil
	default:
		return 0, rangeErr(fmt.Sprintf("%s must be \"2-digit\" or \"numeric\"", key))
	}
}

func parseMonth(val *string) (Month, error) {
	if val == nil {
		return 0, nil
	}
	switch *val {
	case "2-digit":
		return MonthTwoDigit, nil
	case "numeric":
		return MonthNumeric, nil
	case "narrow":
		return MonthNarrow, nil
	case "short":
		return MonthShort, nil
	case "long":
		return MonthLong, nil
	default:
		return 0, rangeErr("month must be \"2-digit\", \"numeric\", \"narrow\", \"short\", or \"long\"")
	}
}

func parseZoneName(val *string) (TimeZoneName, error) {
	if val == nil {
		return 0, nil
	}
	switch *val {
	case "short":
		return TZShort, nil
	case "long":
		return TZLong, nil
	case "shortOffset":
		return TZShortOffset, nil
	case "longOffset":
		return TZLongOffset, nil
	case "shortGeneric":
		return TZShortGeneric, nil
	case "longGeneric":
		return TZLongGeneric, nil
	default:
		return 0, rangeErr("timeZoneName must be \"short\", \"long\", \"shortOffset\", \"longOffset\", \"shortGeneric\", or \"longGeneric\"")
	}
}

func parseFractional(val *float64) (uint8, error) {
	// GetNumberOption floors the number and requires it to lie in [1, 3].
	if val == nil {
		return 0, nil
	}
	v := math.Floor(*val)
	if math.IsNaN(v) || v < minFractionalDigits || v > maxFractionalDigits {
		return 0, rangeErr("fractionalSecondDigits is out of range")
	}
	return uint8(v), nil
}

func parseStyle(val *string, key string) (Style, error) {
	if val == nil {
		return 0, nil
	}
	switch *val {
	case "full":
		return StyleFull, nil
	case "long":
		return StyleLong, nil
	case "medium":
		return StyleMedium, nil
	case "short":
		return StyleShort, nil
	default:
		return 0, rangeErr(fmt.Sprintf("%s must be \"full\", \"long\", \"medium\", or \"short\"", key))
	}
}

func resolveStyles(request *Request, resolved *DateOptions) (bool, error) {
	// Parse dateStyle and timeStyle; return false when neither is specified.
	o := &request.Options
	dateStyle, err := parseStyle(o.DateStyle, "dateStyle")
	if err != nil {
		return false, err
	}
	timeStyle, err := parseStyle(o.TimeStyle, "timeStyle")
	if err != nil {
		return false, err
	}
	if dateStyle == 0 && timeStyle == 0 {
		return false, nil
	}

	// Reject combinations of style options with explicit component fields.
	hasExplicit := o.Weekday != nil || o.Era != nil || o.Year != nil ||
		o.Month != nil || o.Day != nil || o.DayPeriod != nil ||
		o.Hour != nil || o.Minute != nil || o.Second != nil ||
		o.FractionalSecondDigits != nil || o.TimeZoneName != nil
	if hasExplicit {
		return false, typeErr("dateStyle and timeStyle may not be used with other DateTimeFormat options")
	}
	if request.Kind == KindTime && dateStyle != 0 {
		return false, typeErr("dateStyle is specified while formatting time is requested")
	}
	if request.Kind == KindDate && timeStyle != 0 {
		return false, typeErr("timeStyle is specified while formatting date is requested")
	}

	// Record the styles in the resolved options.
	resolved.DateStyle = dateStyle
	resolved.TimeStyle = timeStyle
	return true, nil
}

func resolveFields(request *Request, resolved *DateOptions) error {
	// Validate each individual date/time component option.
	o := &request.Options
	weekday, err := parseWidth(o.Weekday, "weekday")
	if err != nil {
		return err
	}
	era, err := parseWidth(o.Era, "era")
	if err != nil {
		return err
	}

	// Validate year and month options.
	year, err := parseDigits(o.Year, "year")
	if err != nil {
		return err
	}
	month, err := parseMonth(o.Month)
	if err != nil {
		return err
	}

	// Validate day, dayPeriod, and time-side component options.
	day, err := parseDigits(o.Day, "day")
	if err != nil {
		return err
	}
	dayPeriod, err := parseWidth(o.DayPeriod, "dayPeriod")
	if err != nil {
		return err
	}
	hour, err := parseDigits(o.Hour, "hour")
	if err != nil {
		return err
	}
	minute, err := parseDigits(o.Minute, "minute")
	if err != nil {
		return err
	}

	// Validate second, fractionalSecondDigits, and timeZoneName.
	second, err := parseDigits(o.Second, "second")
	if err != nil {
		return err
	}
	fractional, err := parseFractional(o.FractionalSecondDigits)
	if err != nil {
		return err
	}
	zoneName, err := parseZoneName(o.TimeZoneName)
	if err != nil {
		return err
	}

	// Apply method defaults when no required component for the method kind was supplied.
	dateGate := request.Kind == KindDateTime || request.Kind == KindDate
	timeGate := request.Kind == KindDateTime || request.Kind == KindTime
	needDefaults := true
	if dateGate && (weekday != 0 || year != 0 || month != 0 || day != 0) {
		needDefaults = false
	}
	if timeGate && (dayPeriod != 0 || hour != 0 || minute != 0 || second != 0 || fractional != 0) {
		needDefaults = false
	}

	// Populate numeric defaults for the method's date and/or time components.
	if needDefaults {
		if dateGate {
			year = DigitsNumeric
			month = MonthNumeric
			day = DigitsNumeric
		}
		if timeGate {
			hour = DigitsNumeric
			minute = DigitsNumeric
			second = DigitsNumeric
		}
	}

	// Store resolved date-side component options.
	resolved.Weekday = weekday
	resolved.Era = era
	resolved.Year = year
	resolved.Month = month
	resolved.Day = day

	// Store resolved time-side and zone component options.
	resolved.DayPeriod = dayPeriod
	resolved.Hour = hour
	resolved.Minute = minute
	resolved.Second = second
	resolved.FractionalSecondDigits = fractional
	resolved.TimeZoneName = zoneName
	return nil
}

// parseTimeZone resolves an IANA time zone name or fixed UTC offset string.
func parseTimeZone(name string) (*time.Location, error) {
	// Reject empty names and normalize common UTC aliases.
	// "Local" is Go's alias for the host zone, not an IANA time zone name.
	if name == "" || name == "Local" {
		return nil, fmt.Errorf("unknown time zone %q", name)
	}
	if strings.EqualFold(name, "UTC") || strings.EqualFold(name, "GMT") || name == "Z" {
		return time.UTC, nil
	}

	// Support fixed UTC offsets such as +05:30, -04:00, +0200, or UTC+02:00.
	if loc, ok := parseFixedOffset(name); ok {
		return loc, nil
	}

	// Delegate IANA names to Go's tzdata loader.
	return time.LoadLocation(name)
}

func parseFixedOffset(name string) (*time.Location, bool) {
	// Strip optional UTC/GMT prefix for offset forms like UTC+02:00.
	s := name
	if strings.HasPrefix(s, "UTC") || strings.HasPrefix(s, "GMT") {
		s = s[3:]
	}
	if len(s) < 3 || (s[0] != '+' && s[0] != '-') {
		return nil, false
	}
	sign := 1
	if s[0] == '-' {
		sign = -1
	}

	// Parse HH, HHMM, or HH:MM hour and minute components.
	rest := s[1:]
	var hh, mm int
	switch len(rest) {
	case 2:
		if !isASCIIDigit(rest) {
			return nil, false
		}
		hh = int(rest[0]-'0')*10 + int(rest[1]-'0')
	case 4:
		if !isASCIIDigit(rest) {
			return nil, false
		}
		hh = int(rest[0]-'0')*10 + int(rest[1]-'0')
		mm = int(rest[2]-'0')*10 + int(rest[3]-'0')
	case 5:
		if rest[2] != ':' || !isASCIIDigit(rest[:2]) || !isASCIIDigit(rest[3:]) {
			return nil, false
		}
		hh = int(rest[0]-'0')*10 + int(rest[1]-'0')
		mm = int(rest[3]-'0')*10 + int(rest[4]-'0')
	default:
		return nil, false
	}

	// Reject an hour or minute out of range, and build a fixed zone for the
	// offset.
	if hh > 23 || mm > 59 {
		return nil, false
	}
	offsetSecs := sign * (hh*3600 + mm*60)
	return time.FixedZone(name, offsetSecs), true
}

func cloneStr(s *string) *string {
	if s == nil {
		return nil
	}
	v := *s
	return &v
}

func cloneBool(b *bool) *bool {
	if b == nil {
		return nil
	}
	v := *b
	return &v
}
