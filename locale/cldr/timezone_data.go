package cldr

import (
	_ "embed"
	"sync"
)

// timezoneBlob is ICU4X 2.4's time zone data as cldr-tables.rs exports it:
// the IANA names IanaParser knows, each zone's metazone periods, and the
// time zone name markers the JS styles read. The exemplar cities are left
// out: only the VVV style reads them.
//
//go:embed timezone.bin
var timezoneBlob []byte

// tzPeriod is a zone's offsets and metazone from start, in quarter hours
// since the Unix epoch, as TimezonePeriods::get returns them. Offsets are in
// seconds; mz zero means no metazone.
type tzPeriod struct {
	start  uint32
	std    int32
	dst    int32
	hasDst bool
	mz     uint8
	kind   uint8
}

// The metazone membership kinds, MetazoneMembershipKind.
const (
	tzBehavesLikeGolden = iota
	tzCustomVariants
	tzCustomTransitions
)

// tzEssentials are TimeZoneEssentials: the offset separator, the offset
// pattern with U+0001 for the offset, and the text for an unknown offset.
type tzEssentials struct {
	separator string
	pattern   string
	unknown   string
}

// tzLocations are Locations: location names by zone and the patterns that
// place one, U+0001 marking the location and, in partial, U+0002 the name.
type tzLocations struct {
	names    map[string]string
	generic  string
	standard string
	daylight string
	partial  string
}

// tzGenericNames are MetazoneGenericNames: names by metazone and the zones
// that override them.
type tzGenericNames struct {
	defaults  map[uint8]string
	overrides map[string]string
}

// tzVariantKey is a zone or metazone with a variant: 0 standard, 1 daylight.
type tzVariantKey[K comparable] struct {
	key     K
	variant uint8
}

// tzSpecificNames are MetazoneSpecificNames: names by metazone and variant,
// the zones that override them, and the metazones whose long standard name
// is their standard long generic name.
type tzSpecificNames struct {
	defaults    map[tzVariantKey[uint8]]string
	overrides   map[tzVariantKey[string]]string
	useStandard map[uint8]bool
}

// tzLazy is a table decoded on first use. The blob holds every locale's
// tables; a formatter touches a few, so decoding them all would build
// about a million map entries no caller reads.
type tzLazy[T any] struct {
	raw  []byte
	once sync.Once
	v    T
	read func(*blobReader) T
}

// get decodes the table once and returns it.
func (z *tzLazy[T]) get() T {
	z.once.Do(func() {
		z.v = z.read(&blobReader{b: z.raw})
		z.raw = nil
	})
	return z.v
}

// timezoneTables are the decoded time zone data. The name sections hold
// their tables undecoded until a formatter looks one up.
type timezoneTables struct {
	iana          map[string]string
	periods       map[string][]tzPeriod
	essentials    dtSection[*tzLazy[*tzEssentials]]
	locations     dtSection[*tzLazy[*tzLocations]]
	locationsRoot dtSection[*tzLazy[*tzLocations]]
	genericLong   dtSection[*tzLazy[*tzGenericNames]]
	genericShort  dtSection[*tzLazy[*tzGenericNames]]
	standardLong  dtSection[*tzLazy[*tzGenericNames]]
	specificLong  dtSection[*tzLazy[*tzSpecificNames]]
	specificShort dtSection[*tzLazy[*tzSpecificNames]]
}

// timezones decodes the time zone blob's index once.
var timezones = sync.OnceValue(func() *timezoneTables {
	return decodeTimezones(timezoneBlob)
})

// skipStr skips a length-prefixed string.
func (r *blobReader) skipStr() { r.take(r.count()) }

// lazySection reads a section whose tables skip consumes, keeping each
// table's bytes for read to decode on first use.
func lazySection[T any](r *blobReader, skip func(*blobReader), read func(*blobReader) T) dtSection[*tzLazy[T]] {
	return readSection(r, func(r *blobReader) *tzLazy[T] {
		start := r.b
		skip(r)
		return &tzLazy[T]{raw: start[:len(start)-len(r.b)], read: read}
	})
}

// readZoneMap reads a count and that many zone and name pairs.
func readZoneMap(r *blobReader) map[string]string {
	n := r.count()
	m := make(map[string]string, n)
	for range n {
		k := r.str()
		m[k] = r.str()
	}
	return m
}

// skipZoneMap skips what readZoneMap reads.
func skipZoneMap(r *blobReader) {
	for range r.count() {
		r.skipStr()
		r.skipStr()
	}
}

// readEssentials reads the separator, pattern and unknown offset text.
func readEssentials(r *blobReader) *tzEssentials {
	return &tzEssentials{separator: r.str(), pattern: r.str(), unknown: r.str()}
}

// skipEssentials skips what readEssentials reads.
func skipEssentials(r *blobReader) {
	for range 3 {
		r.skipStr()
	}
}

// readLocations reads the location names and the four patterns.
func readLocations(r *blobReader) *tzLocations {
	return &tzLocations{names: readZoneMap(r), generic: r.str(), standard: r.str(), daylight: r.str(), partial: r.str()}
}

// skipLocations skips what readLocations reads.
func skipLocations(r *blobReader) {
	skipZoneMap(r)
	for range 4 {
		r.skipStr()
	}
}

// readGenericNames reads the names by metazone, then the overrides.
func readGenericNames(r *blobReader) *tzGenericNames {
	// Read the names by metazone.
	n := r.count()
	g := &tzGenericNames{defaults: make(map[uint8]string, n)}
	for range n {
		mz := r.u8()
		g.defaults[mz] = r.str()
	}
	g.overrides = readZoneMap(r)
	return g
}

// skipGenericNames skips what readGenericNames reads.
func skipGenericNames(r *blobReader) {
	for range r.count() {
		r.u8()
		r.skipStr()
	}
	skipZoneMap(r)
}

// readSpecificNames reads the names by metazone and variant, the overrides
// by zone and variant, and the metazones using their standard names.
func readSpecificNames(r *blobReader) *tzSpecificNames {
	// Read the names by metazone and variant.
	n := r.count()
	s := &tzSpecificNames{defaults: make(map[tzVariantKey[uint8]]string, n)}
	for range n {
		mz := r.u8()
		v := r.u8()
		s.defaults[tzVariantKey[uint8]{mz, v}] = r.str()
	}

	// Read the overrides by zone and variant.
	n = r.count()
	s.overrides = make(map[tzVariantKey[string]]string, n)
	for range n {
		tz := r.str()
		v := r.u8()
		s.overrides[tzVariantKey[string]{tz, v}] = r.str()
	}

	// Read the metazones whose long standard name is their generic name.
	n = r.count()
	s.useStandard = make(map[uint8]bool, n)
	for range n {
		s.useStandard[r.u8()] = true
	}
	return s
}

// skipSpecificNames skips what readSpecificNames reads.
func skipSpecificNames(r *blobReader) {
	for range r.count() {
		r.take(2)
		r.skipStr()
	}
	for range r.count() {
		r.skipStr()
		r.u8()
		r.skipStr()
	}
	r.take(r.count())
}

// decodeTimezones decodes the blob in the order timezone_blob writes it.
func decodeTimezones(b []byte) *timezoneTables {
	// Check the magic.
	r := &blobReader{b: b}
	if string(r.take(16)) != "ICU4XTIMEZONE24\x00" {
		panic("cldr: time zone data has the wrong magic")
	}

	// Read the IANA names and each zone's periods.
	t := &timezoneTables{iana: readZoneMap(r)}
	n := r.count()
	t.periods = make(map[string][]tzPeriod, n)
	for range n {
		tz := r.str()
		ps := make([]tzPeriod, r.count())
		for i := range ps {
			p := &ps[i]
			p.start, p.std = r.u32(), int32(r.u32())
			p.hasDst, p.dst = r.u8() != 0, int32(r.u32())
			p.mz, p.kind = r.u8(), r.u8()
		}
		t.periods[tz] = ps
	}

	// Index the essentials and location sections.
	t.essentials = lazySection(r, skipEssentials, readEssentials)
	t.locations = lazySection(r, skipLocations, readLocations)
	t.locationsRoot = lazySection(r, skipLocations, readLocations)

	// Index the name sections, then check nothing is left.
	t.genericLong = lazySection(r, skipGenericNames, readGenericNames)
	t.genericShort = lazySection(r, skipGenericNames, readGenericNames)
	t.standardLong = lazySection(r, skipGenericNames, readGenericNames)
	t.specificLong = lazySection(r, skipSpecificNames, readSpecificNames)
	t.specificShort = lazySection(r, skipSpecificNames, readSpecificNames)
	if len(r.b) != 0 {
		panic("cldr: time zone data has trailing bytes")
	}
	return t
}
