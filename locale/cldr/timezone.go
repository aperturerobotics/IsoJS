package cldr

import (
	"strconv"
	"strings"
)

// ZoneStyle is ICU4X's ZoneStyle for the styles a formatter can take.
type ZoneStyle uint8

// The zone styles, by their pattern field.
const (
	// ZoneNone shows no zone.
	ZoneNone ZoneStyle = iota
	// ZoneSpecificShort is "z": PDT, else GMT-7.
	ZoneSpecificShort
	// ZoneSpecificLong is "zzzz": Pacific Daylight Time, else GMT-07:00.
	ZoneSpecificLong
	// ZoneOffsetShort is "O": GMT-7.
	ZoneOffsetShort
	// ZoneOffsetLong is "OOOO": GMT-07:00.
	ZoneOffsetLong
	// ZoneGenericShort is "v": PT, else Los Angeles Time, else GMT-7.
	ZoneGenericShort
	// ZoneGenericLong is "vvvv": Pacific Time, else Los Angeles Time, else
	// GMT-07:00.
	ZoneGenericLong
)

// TimeZoneInfo is the zone a formatter names: ICU4X's TimeZoneInfo at a
// time, with a BCP-47 zone id, an optional UTC offset and the instant whose
// metazone names apply. The zero value is the unknown zone with no offset.
type TimeZoneInfo struct {
	id        string
	offset    int32
	hasOffset bool
	ts        uint32
}

// TimeZoneFromIANA is the BCP-47 zone ICU4X's TimeZone::from_iana_id gives
// an IANA name, matched ignoring ASCII case, or "unk" for a name it does not
// know.
func TimeZoneFromIANA(name string) string {
	if tz, ok := timezones().iana[asciiLower(name)]; ok {
		return tz
	}
	return "unk"
}

// asciiLower lowercases ASCII letters only, as the IANA lookup folds case.
func asciiLower(s string) string {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= 'A' && c <= 'Z' {
			b := []byte(s)
			for j := i; j < len(b); j++ {
				if c := b[j]; c >= 'A' && c <= 'Z' {
					b[j] = c + 'a' - 'A'
				}
			}
			return string(b)
		}
	}
	return s
}

// NewTimeZoneInfo is TimeZone::with_offset(Some(offset)) at
// ZoneNameTimestamp::from_epoch_seconds(epochSeconds), for zone id with
// offset in seconds. A fixed-offset zone given another offset becomes the
// unknown zone with no offset, as with_offset makes it.
func NewTimeZoneInfo(id string, offset int32, epochSeconds int64) TimeZoneInfo {
	z := TimeZoneInfo{id: id, offset: offset, hasOffset: true, ts: zoneNameTimestamp(epochSeconds)}
	if fixed, ok := fixedOffset(id); ok && fixed != offset {
		z.id, z.offset, z.hasOffset = "unk", 0, false
	}
	return z
}

// fixedOffset is the offset of a fixed-offset zone: utc, gmt, utceNN and
// utcwNN.
func fixedOffset(id string) (int32, bool) {
	// Name the fixed zones, then the hour offsets.
	switch {
	case id == "utc" || id == "gmt":
		return 0, true
	case len(id) != 6 || !strings.HasPrefix(id, "utc"):
		return 0, false
	}

	// The two digits name the hours, east positive.
	h, err := strconv.ParseInt(id[4:], 10, 32)
	if err != nil || id[4] < '0' || id[4] > '1' {
		return 0, false
	}
	switch {
	case id[3] == 'e' && h >= 1 && h <= 14:
		return int32(h) * 3600, true
	case id[3] == 'w' && h >= 1 && h <= 12:
		return -int32(h) * 3600, true
	}
	return 0, false
}

// zoneNameTimestamp is ZoneNameTimestamp::from_epoch_seconds: quarter
// hours since the epoch, clamped to 24 bits, with the few transitions that
// fall between quarter hours moved to the next one.
func zoneNameTimestamp(secs int64) uint32 {
	for _, r := range [...][2]int64{
		{63593070, 63593100}, {307622400, 307622700}, {576041460, 576042300},
		{576043260, 576044100}, {594180060, 594180900}, {607491060, 607491900},
		{1601740860, 1601741700}, {1633190460, 1633191300}, {1664640060, 1664640900},
	} {
		if secs >= r[0] && secs < r[1] {
			secs = r[1]
			break
		}
	}
	return uint32(min(max(secs/60/15, 0), 0xFFFFFF))
}

// dtZone is a formatter's zone part: its style and the name tables the
// style loads, as load_time_zone_field_* loads them.
type dtZone struct {
	style         ZoneStyle
	essentials    *tzEssentials
	locations     *tzLocations
	locationsRoot *tzLocations
	generic       *tzGenericNames
	standard      *tzGenericNames
	specific      *tzSpecificNames
}

// loadZone loads the tables style needs for l.
func loadZone(style ZoneStyle, l Locale) (*dtZone, error) {
	// Every style may fall back to the localized offset.
	t := timezones()
	z := &dtZone{style: style}
	ok := true
	lookup := func(s *dtSection[*tzLazy[*tzGenericNames]]) *tzGenericNames {
		v, found := s.lookup("", l)
		ok = ok && found
		if !found {
			return nil
		}
		return v.get()
	}
	if e, found := t.essentials.lookup("", l); found {
		z.essentials = e.get()
	} else {
		ok = false
	}

	// The non-location styles add their names and the locations.
	long := style == ZoneSpecificLong || style == ZoneGenericLong
	if style == ZoneSpecificLong || style == ZoneGenericShort || style == ZoneGenericLong {
		loc, found := t.locations.lookup("", l)
		root, rootFound := t.locationsRoot.lookup("", l)
		if !found || !rootFound {
			return nil, ErrDatetimeData
		}
		z.locations, z.locationsRoot = loc.get(), root.get()
	}
	switch style {
	case ZoneSpecificShort, ZoneSpecificLong:
		s := &t.specificShort
		if long {
			s = &t.specificLong
			z.standard = lookup(&t.standardLong)
		}
		v, found := s.lookup("", l)
		ok = ok && found
		if found {
			z.specific = v.get()
		}
	case ZoneGenericShort:
		z.generic = lookup(&t.genericShort)
		z.standard = z.generic
	case ZoneGenericLong:
		z.generic = lookup(&t.genericLong)
		z.standard = lookup(&t.standardLong)
	}
	if !ok {
		return nil, ErrDatetimeData
	}
	return z, nil
}

// periodAt is TimezonePeriods::get: id's period at ts.
func periodAt(id string, ts uint32) (tzPeriod, bool) {
	// A zone without periods has no metazone.
	ps := timezones().periods[id]
	if len(ps) == 0 {
		return tzPeriod{}, false
	}

	// Find the last period starting at or before ts.
	i := 0
	for lo, hi := 1, len(ps); lo < hi; {
		mid := int(uint(lo+hi) >> 1)
		if ps[mid].start <= ts {
			i, lo = mid, mid+1
		} else {
			hi = mid
		}
	}
	return ps[i], true
}

// matches reports whether in's offset is one p's zone uses; with no offset
// it matches.
func (p tzPeriod) matches(in TimeZoneInfo) bool {
	return !in.hasOffset || in.offset == p.std || p.hasDst && in.offset == p.dst
}

// location is id's location name.
func (z *dtZone) location(id string) (string, bool) {
	if n, ok := z.locations.names[id]; ok {
		return n, true
	}
	n, ok := z.locationsRoot.names[id]
	return n, ok
}

// writeZone writes in's zone as perform_timezone_fallback tries its style's
// units: the first that does not fall back writes.
func (s *dtState) writeZone(in TimeZoneInfo) {
	// Try the names, then the localized offset, which always writes.
	z := s.f.zone
	long := z.style == ZoneSpecificLong || z.style == ZoneGenericLong || z.style == ZoneOffsetLong
	var name string
	ok := false
	switch z.style {
	case ZoneSpecificShort, ZoneSpecificLong:
		name, ok = z.specificNonLocation(in, long)
	case ZoneGenericShort, ZoneGenericLong:
		if name, ok = z.genericNonLocation(in); !ok {
			name, ok = z.genericLocation(in)
		}
	}
	if ok {
		s.b.WriteString(name)
		return
	}
	s.localizedOffset(in, long)
}

// specificNonLocation is SpecificNonLocationFormat: the zone's name for
// the variant its offset selects.
func (z *dtZone) specificNonLocation(in TimeZoneInfo, long bool) (string, bool) {
	// The offset must be the period's standard or daylight one.
	if !in.hasOffset {
		return "", false
	}
	p, ok := periodAt(in.id, in.ts)
	if !ok {
		return "", false
	}
	var variant uint8
	switch {
	case p.hasDst && in.offset == p.dst:
		variant = 1
	case in.offset == p.std:
		variant = 0
	default:
		return "", false
	}

	// A zone's own name wins, then the metazone's.
	if n, ok := z.specific.overrides[tzVariantKey[string]{in.id, variant}]; ok {
		return n, true
	}
	if p.mz == 0 || p.kind == tzCustomVariants && variant != 0 {
		return "", false
	}
	if variant == 0 && long && z.specific.useStandard[p.mz] {
		if n, ok := z.standard.defaults[p.mz]; ok {
			return n, true
		}
		return z.genericLocation(in)
	}
	if n, ok := z.specific.defaults[tzVariantKey[uint8]{p.mz, variant}]; ok {
		return n, true
	}

	// A long name deduplicated against the location format is the location
	// in the variant's pattern.
	if !long {
		return "", false
	}
	loc, ok := z.location(in.id)
	if !ok {
		return "", false
	}
	pattern := z.locations.standard
	if variant == 1 {
		pattern = z.locations.daylight
	}
	return strings.Replace(pattern, "\x01", loc, 1), true
}

// genericNonLocation is GenericNonLocationFormat: the metazone's generic
// name, placed with the location when the zone's transitions differ.
func (z *dtZone) genericNonLocation(in TimeZoneInfo) (string, bool) {
	// The offset must be one the zone uses.
	p, ok := periodAt(in.id, in.ts)
	if !ok || !p.matches(in) {
		return "", false
	}

	// A zone's own name wins, then the metazone's.
	if n, ok := z.generic.overrides[in.id]; ok {
		return n, true
	}
	if n, ok := z.standard.overrides[in.id]; ok {
		return n, true
	}

	// A metazone whose variants are the zone's own has no generic name.
	if p.mz == 0 || p.kind == tzCustomVariants {
		return "", false
	}
	name, ok := z.generic.defaults[p.mz]
	if !ok {
		if name, ok = z.standard.defaults[p.mz]; !ok {
			return "", false
		}
	}

	// A zone whose transitions differ from the metazone's adds its location.
	if p.kind != tzCustomTransitions {
		return name, true
	}
	loc, ok := z.location(in.id)
	if !ok {
		return "", false
	}
	return strings.NewReplacer("\x01", loc, "\x02", name).Replace(z.locations.partial), true
}

// genericLocation is GenericLocationFormat: the location in the generic
// pattern, unless the offset is not one the zone uses.
func (z *dtZone) genericLocation(in TimeZoneInfo) (string, bool) {
	if p, ok := periodAt(in.id, in.ts); ok && !p.matches(in) {
		return "", false
	}
	loc, ok := z.location(in.id)
	if !ok {
		return "", false
	}
	return strings.Replace(z.locations.generic, "\x01", loc, 1), true
}

// localizedOffset is LocalizedOffsetFormat: the offset in the locale's
// pattern, its hours signed, then minutes when long or nonzero and seconds
// when nonzero, in the locale's digits.
func (s *dtState) localizedOffset(in TimeZoneInfo, long bool) {
	// An unknown offset has its own text.
	e := s.f.zone.essentials
	if !in.hasOffset {
		s.b.WriteString(e.unknown)
		return
	}

	// Write the pattern before the offset.
	before, after, _ := strings.Cut(e.pattern, "\x01")
	s.b.WriteString(before)

	// Write the signed hours, padded when long.
	sym := &s.f.symbols
	hours := in.offset / 3600
	width := 0
	if long {
		width = 2
	}
	if in.offset >= 0 {
		s.b.WriteString(sym.PlusPrefix)
		s.localDigits(int64(hours), width)
		s.b.WriteString(sym.PlusSuffix)
	} else {
		s.b.WriteString(sym.MinusPrefix)
		s.localDigits(int64(-hours), width)
		s.b.WriteString(sym.MinusSuffix)
	}

	// Write the minutes and seconds, then the rest of the pattern.
	minutes := absU(int64(in.offset % 3600 / 60))
	seconds := absU(int64(in.offset % 60))
	if long || minutes != 0 || seconds != 0 {
		s.b.WriteString(e.separator)
		s.localDigits(int64(minutes), 2)
	}
	if seconds != 0 {
		s.b.WriteString(e.separator)
		s.localDigits(int64(seconds), 2)
	}
	s.b.WriteString(after)
}

// localDigits writes n, not negative, padded to width with the locale's
// digits.
func (s *dtState) localDigits(n int64, width int) {
	mag := strconv.FormatInt(n, 10)
	for i := len(mag); i < width; i++ {
		s.b.WriteRune(s.f.digits[0])
	}
	for i := 0; i < len(mag); i++ {
		s.b.WriteRune(s.f.digits[mag[i]-'0'])
	}
}
