package strings_test

import (
	"math"
	"slices"
	stdstrings "strings"
	"testing"

	psstrings "github.com/aperturerobotics/isojs/strings"
)

func TestStringsInternAndLookup(t *testing.T) {
	// Verify interning deduplicates strings and preserves insertion order.
	st := psstrings.New()
	a := st.Intern("alpha")
	b := st.Intern("beta")
	a2 := st.Intern("alpha")

	if a != a2 {
		t.Fatalf("expected identical atom for alpha, got %d vs %d", a, a2)
	}
	if a == b {
		t.Fatalf("expected distinct atoms for alpha and beta")
	}
	if st.Text(a) != "alpha" || st.Text(b) != "beta" {
		t.Fatalf("unexpected text lookup: %q, %q", st.Text(a), st.Text(b))
	}
	if st.Len() != 2 {
		t.Fatalf("expected len 2, got %d", st.Len())
	}
	if st.Text(psstrings.Atom(99)) != "" {
		t.Fatalf("expected empty string for out-of-range atom")
	}
}

func TestCarriersRoundTripCodeUnits(t *testing.T) {
	// Well-formed, lone-surrogate and U+10FFFF unit slices must round-trip.
	cases := [][]uint16{
		{0x61, 0xD800, 0x62},
		{0xDC00, 0xD800},
		{0xD83D, 0xDE00},
		{0xDBFF, 0xDFFF, 0xD800},
		{0xDBFF, 0xDFFF},
		{},
	}
	for _, units := range cases {
		if got := psstrings.UnitsOf(psstrings.FromUnits(units)); !slices.Equal(got, units) {
			t.Errorf("UnitsOf(FromUnits(%x)) = %x", units, got)
		}
	}
	if psstrings.HasMark(psstrings.FromUnits([]uint16{0xD83D, 0xDE00})) {
		t.Errorf("a paired emoji needs no carrier")
	}
	if !psstrings.HasMark(psstrings.FromUnits([]uint16{0xDBFF, 0xDFFF})) {
		t.Errorf("U+10FFFF must be escaped with Mark")
	}
}

func TestCodePointAtSpansCarrierEscapes(t *testing.T) {
	// A lone surrogate escape is one code point of two runes.
	text := psstrings.FromUnits([]uint16{'a', 0xD800, 'b'})
	if cp, ok := psstrings.CodePointAt(text, 0); !ok || cp != "a" {
		t.Fatalf("CodePointAt(0) = %q, %v", cp, ok)
	}
	cp, ok := psstrings.CodePointAt(text, 1)
	if !ok || !slices.Equal(psstrings.UnitsOf(cp), []uint16{0xD800}) {
		t.Fatalf("CodePointAt(1) = %q, %v", cp, ok)
	}
	if _, ok := psstrings.CodePointAt(text, len(text)); ok {
		t.Fatalf("CodePointAt past the end must fail")
	}
}

func TestAllocationJoinsSurrogatesThatMeet(t *testing.T) {
	// A lone high and a lone low surrogate joined become one character.
	s := psstrings.NewStrings()
	h := s.AllocUnits([]uint16{0xD83D})
	l := s.AllocUnits([]uint16{0xDE00})
	if !s.IsWTF(h) || !s.IsWTF(l) {
		t.Fatalf("lone surrogates must be carriers")
	}
	joined := s.Concat([]psstrings.StrID{h, l})
	if s.IsWTF(joined) || s.Get(joined) != "\U0001F600" {
		t.Fatalf("joined = %q (wtf %v), want emoji", s.Get(joined), s.IsWTF(joined))
	}

	// The reverse order stays two lone surrogates.
	back := s.Concat([]psstrings.StrID{l, h})
	if !slices.Equal(s.Sref(back).UTF16(), []uint16{0xDE00, 0xD83D}) {
		t.Fatalf("reversed UTF16 = %x", s.Sref(back).UTF16())
	}
	if got := psstrings.HostText(s.Get(back)); got != "\uFFFD\uFFFD" {
		t.Fatalf("HostText(reversed) = %q", got)
	}
}

func TestShortStringsShareABufferAndKeepTheirText(t *testing.T) {
	// Short results share one buffer; extending one never changes another.
	s := psstrings.NewStrings()
	k := s.AllocStatic("k")
	a, ok := s.ConcatNum(k, 12, false)
	if !ok {
		t.Fatalf("ConcatNum refused a short string")
	}
	if !s.AppendsInPlace(a) {
		t.Fatalf("a ends the shared buffer, so it should append in place")
	}
	b := s.Concat([]psstrings.StrID{a, k})
	c := s.Concat([]psstrings.StrID{a, a})
	d, _ := s.ConcatNum(k, -1.5, true)
	n := s.AllocNum(1e21)
	want := []string{"k12", "k12k", "k12k12", "-1.5k", "1e+21"}
	for i, id := range []psstrings.StrID{a, b, c, d, n} {
		if got := s.Get(id); got != want[i] {
			t.Errorf("string %d = %q, want %q", i, got, want[i])
		}
	}

	// A builder leaves the shared buffer and later strings keep their text.
	s.SetBuilder(a, true)
	s.PushInPlace(a, k)
	s.PushInPlace(a, n)
	for i, w := range []string{"k12k1e+21", "k12k", "k12k12"} {
		if got := s.Get([]psstrings.StrID{a, b, c}[i]); got != w {
			t.Errorf("after push, string %d = %q, want %q", i, got, w)
		}
	}
	if !s.Buf(a).Builder {
		t.Errorf("builder flag lost")
	}

	// Carriers are refused by ConcatNum.
	wide := s.AllocUnits([]uint16{0xD800})
	if _, ok := s.ConcatNum(wide, 1, false); ok || !s.IsWTF(wide) || s.IsWTF(b) {
		t.Fatalf("ConcatNum must refuse carriers")
	}
}

func TestConcatLongAndLoop(t *testing.T) {
	// A long concatenation gets its own buffer; a loop of s = s + x keeps every
	// intermediate value.
	s := psstrings.NewStrings()
	long := s.Alloc(stdstrings.Repeat("x", 100))
	x := s.AllocStr("y")
	cur := long
	var seen []psstrings.StrID
	for range 50 {
		cur = s.Concat([]psstrings.StrID{cur, x})
		seen = append(seen, cur)
	}
	for i, id := range seen {
		want := stdstrings.Repeat("x", 100) + stdstrings.Repeat("y", i+1)
		if s.Get(id) != want {
			t.Fatalf("step %d text = %q", i, s.Get(id))
		}
	}
	if got := s.Get(s.Concat(nil)); got != "" {
		t.Fatalf("Concat(nil) = %q", got)
	}
	// Non-ASCII concatenation without carriers stays plain.
	u := s.Alloc("é")
	j := s.Concat([]psstrings.StrID{u, x})
	if s.Get(j) != "éy" || s.Buf(j).ASCII || s.IsWTF(j) {
		t.Fatalf("non-ASCII concat = %q, %+v", s.Get(j), s.Buf(j))
	}
}

func TestPushInPlaceGrowsAmortized(t *testing.T) {
	// Many in-place pushes keep earlier snapshots intact and the final text exact.
	s := psstrings.NewStrings()
	acc := s.AllocStr("")
	s.SetBuilder(acc, true)
	piece := s.AllocStr("ab")
	other := s.AllocStr("zz")
	var b stdstrings.Builder
	for i := range 1000 {
		s.PushInPlace(acc, piece)
		b.WriteString("ab")
		if i == 10 {
			// A string made from the builder mid-way must not observe later pushes.
			snap := s.Concat([]psstrings.StrID{acc, other})
			defer func(want string) {
				if s.Get(snap) != want {
					t.Errorf("snapshot changed: %q", s.Get(snap))
				}
			}(b.String() + "zz")
		}
	}
	if s.Get(acc) != b.String() || s.Sref(acc).Len16() != 2000 {
		t.Fatalf("builder length = %d", len(s.Get(acc)))
	}
}

func TestPushInPlaceWithCarriers(t *testing.T) {
	// Builders with lone surrogates keep code units and join pairs when they meet.
	s := psstrings.NewStrings()
	base := s.AllocUnits([]uint16{0xD800})
	ch := s.AllocStatic("x")
	s.SetBuilder(base, true)
	for range 200 {
		s.PushInPlace(base, ch)
	}
	if !s.IsWTF(base) || s.Sref(base).Len16() != 201 || !s.Buf(base).Builder {
		t.Fatalf("carrier builder len16 = %d", s.Sref(base).Len16())
	}

	hi := s.AllocUnits([]uint16{'a', 0xD83D})
	lo := s.AllocUnits([]uint16{0xDE00})
	s.PushInPlace(hi, lo)
	if s.IsWTF(hi) || s.Get(hi) != "a\U0001F600" {
		t.Fatalf("joined builder = %q", s.Get(hi))
	}
}

func TestExternalMarksStayOneCodePoint(t *testing.T) {
	// A real U+10FFFF from outside the run survives as one code point.
	s := psstrings.NewStrings()
	id := s.Alloc(psstrings.ExternalText("\U0010FFFF"))
	if !slices.Equal(s.Sref(id).UTF16(), []uint16{0xDBFF, 0xDFFF}) {
		t.Fatalf("UTF16 = %x", s.Sref(id).UTF16())
	}
	if got := psstrings.HostText(s.Get(id)); got != "\U0010FFFF" {
		t.Fatalf("HostText = %q", got)
	}
	if !s.Sref(id).WellFormed() {
		t.Fatalf("U+10FFFF is well formed")
	}
	var b stdstrings.Builder
	psstrings.PushChar(&b, psstrings.Mark)
	if b.String() != psstrings.ExternalText(string(psstrings.Mark)) {
		t.Fatalf("PushChar must double Mark like ExternalText")
	}
}

func TestInternCarriersAndStatics(t *testing.T) {
	// Carrier keys are canonical; static and ID interning share the table.
	s := psstrings.NewStrings()
	id := s.AllocUnits([]uint16{0xD800, 'k'})
	a := s.InternID(id)
	if got := s.Intern(s.Get(id)); got != a {
		t.Fatalf("Intern(carrier) = %d, want %d", got, a)
	}
	st := s.InternStatic("length")
	if s.Intern("length") != st || !s.IsBuiltin(s.AtomStr(st)) {
		t.Fatalf("InternStatic mismatch")
	}
	if l, ok := s.Lookup("length"); !ok || l != st {
		t.Fatalf("Lookup(length) = %d, %v", l, ok)
	}
	if _, ok := s.Lookup("missing"); ok {
		t.Fatalf("Lookup must not intern")
	}
}

func TestAtomsAndIndexes(t *testing.T) {
	// Well-known symbols come first and are unreachable from string keys.
	s := psstrings.NewStrings()
	if s.Len() != int(psstrings.SymLast)+1 {
		t.Fatalf("symbol atoms = %d", s.Len())
	}
	if s.Text(psstrings.SymIterator) != "Symbol(Symbol.iterator)" {
		t.Fatalf("SymIterator text = %q", s.Text(psstrings.SymIterator))
	}
	if a := s.Intern("Symbol(Symbol.iterator)"); a <= psstrings.SymLast {
		t.Fatalf("string reached symbol atom %d", a)
	}

	// Canonical array indexes are recorded per atom.
	for key, want := range map[string]int64{"0": 0, "42": 42, "4294967294": 4294967294, "4294967295": -1, "01": -1, "x": -1, "": -1} {
		i, ok := s.Index(s.Intern(key))
		if (want < 0) == ok || (ok && int64(i) != want) {
			t.Errorf("Index(%q) = %d, %v", key, i, ok)
		}
	}
	if _, ok := s.Index(psstrings.Atom(1 << 30)); ok {
		t.Errorf("out-of-range atom has no index")
	}
}

func TestSliceCompareAndCodeUnits(t *testing.T) {
	// Slicing, comparison and unit access work in UTF-16 terms.
	s := psstrings.NewStrings()
	emoji := s.Alloc("a\U0001F600b")
	r := s.Sref(emoji)
	if r.Len16() != 4 {
		t.Fatalf("Len16 = %d", r.Len16())
	}
	if u, ok := r.CodeUnit(1); !ok || u != 0xD83D {
		t.Fatalf("CodeUnit(1) = %x", u)
	}
	if _, ok := r.CodeUnit(4); ok {
		t.Fatalf("CodeUnit past end")
	}
	cut := r.Slice16(0, 2)
	if !slices.Equal(psstrings.UnitsOf(cut), []uint16{'a', 0xD83D}) || !psstrings.HasMark(cut) {
		t.Fatalf("Slice16 cutting a pair = %q", cut)
	}
	if r.Slice16(1, 3) != "\U0001F600" || r.Slice16(3, 1) != "" || r.Slice16(-5, 99) != "a\U0001F600b" {
		t.Fatalf("Slice16 clamping")
	}
	if s.Sref(s.Alloc("hello")).Slice16(1, 3) != "el" {
		t.Fatalf("ASCII Slice16")
	}

	// U+FF61 sorts after a surrogate pair by code units, though not by code point.
	pair, bmp := s.Sref(s.Alloc("\U0001F600")), s.Sref(s.Alloc("\uFF61"))
	if pair.Cmp16(bmp) != -1 || bmp.Cmp16(pair) != 1 || pair.Cmp16(pair) != 0 {
		t.Fatalf("Cmp16 must order by code units")
	}
	ab, abc := s.Sref(s.Alloc("ab")), s.Sref(s.Alloc("abc"))
	if ab.Cmp16(abc) != -1 || abc.Cmp16(ab) != 1 {
		t.Fatalf("Cmp16 prefix order")
	}
	lone := s.Sref(s.AllocUnits([]uint16{0xDC00}))
	if lone.Cmp16(bmp) != -1 {
		t.Fatalf("Cmp16 with carrier")
	}

	// Iteration matches UTF16 for both stored units and text.
	for _, ref := range []psstrings.StrRef{r, lone, psstrings.RefOf("x\U0001F600")} {
		got := slices.Collect(ref.Iter16().All())
		if !slices.Equal(got, ref.UTF16()) {
			t.Errorf("Iter16 = %x, UTF16 = %x", got, ref.UTF16())
		}
	}
}

func TestWellFormed(t *testing.T) {
	// Lone or reversed surrogates are ill-formed; pairs and plain text are not.
	s := psstrings.NewStrings()
	cases := []struct {
		units []uint16
		want  bool
	}{
		{[]uint16{'a'}, true},
		{[]uint16{0xD83D, 0xDE00}, true},
		{[]uint16{0xD83D}, false},
		{[]uint16{0xDE00}, false},
		{[]uint16{0xDE00, 0xD83D}, false},
		{[]uint16{0xDBFF, 0xDFFF}, true},
		{nil, true},
	}
	for _, c := range cases {
		if got := s.Sref(s.AllocUnits(c.units)).WellFormed(); got != c.want {
			t.Errorf("WellFormed(%x) = %v", c.units, got)
		}
	}
}

func TestOutOfRangeIsLenient(t *testing.T) {
	// Out-of-range IDs read as empty rather than panicking.
	s := psstrings.New()
	if s.Get(5) != "" || s.IsWTF(5) || s.AtomStr(5) != 0 || s.Sref(5).Len16() != 0 {
		t.Fatalf("out-of-range reads must be empty")
	}
	s.PushInPlace(5, 6)
	if s.LiveLen() != 0 {
		t.Fatalf("LiveLen = %d", s.LiveLen())
	}
	// Strings appended straight to Bufs get metadata on demand.
	s.Bufs = append(s.Bufs, "raw")
	if !s.Buf(0).ASCII || s.Sref(0).Len16() != 3 {
		t.Fatalf("raw Bufs entry")
	}
}

func TestFreshCloneIsIndependent(t *testing.T) {
	// Fresh tables share the base image IDs but never each other's growth.
	f1, f2 := psstrings.Fresh(), psstrings.Fresh()
	b1, a1 := f1.Counts()
	a := f1.AllocStr("one")
	f1.SetBuilder(a, true)
	f1.PushInPlace(a, f1.AllocStr("!"))
	c := f1.Clone()
	c.PushInPlace(a, c.AllocStr("?"))
	if f1.Get(a) != "one!" || c.Get(a) != "one!?" {
		t.Fatalf("clone shares growth: %q vs %q", f1.Get(a), c.Get(a))
	}
	if b2, a2 := f2.Counts(); b2 != b1 || a2 != a1 {
		t.Fatalf("Fresh tables differ")
	}
}

func TestSnapshotSaveRestore(t *testing.T) {
	// Strings and atoms after a base round-trip through SaveFrom/Restore.
	src := psstrings.Fresh()
	bufs, atoms := src.Counts()
	src.Intern("k")
	w := src.AllocUnits([]uint16{0xD800})
	src.SetBuilder(w, true)
	src.InternID(w)

	texts, saved := src.SaveFrom(bufs, atoms)
	dst := psstrings.Fresh()
	if err := dst.Restore(texts, saved); err != nil {
		t.Fatal(err)
	}
	for i := bufs; i < len(src.Bufs); i++ {
		id := psstrings.StrID(i)
		if dst.Get(id) != src.Get(id) || dst.IsWTF(id) != src.IsWTF(id) || dst.Buf(id).Builder != src.Buf(id).Builder {
			t.Fatalf("string %d differs after restore", i)
		}
	}
	if a, ok := dst.Lookup("k"); !ok || dst.Text(a) != "k" {
		t.Fatalf("atom k lost")
	}
	if err := dst.Restore(nil, saved); err == nil {
		t.Fatalf("restoring atoms twice must fail")
	}
}

func TestModuleDeltaStrings(t *testing.T) {
	// A module table stores only the delta beyond the base image.
	s := psstrings.Fresh()
	baseBufs, baseAtoms := s.Counts()
	k := s.Intern("key")
	lit := s.Alloc("literal")
	w := s.AllocUnits([]uint16{'x', 0xDC00})

	m, err := psstrings.NewModuleStrings(s)
	if err != nil {
		t.Fatal(err)
	}
	if b, a := m.Counts(); b != baseBufs+3 || a != baseAtoms+1 {
		t.Fatalf("module counts = %d, %d", b, a)
	}
	if m.Text(k) != "key" || m.Get(lit) != "literal" || m.Get(w) != s.Get(w) {
		t.Fatalf("delta lookup mismatch")
	}
	if m.Text(psstrings.SymToStringTag) != "Symbol(Symbol.toStringTag)" {
		t.Fatalf("base atoms resolve through the base image")
	}

	// Rebuilding from the raw delta gives an equivalent table.
	r := psstrings.ModuleStringsFromDelta(m.DeltaText(), m.DeltaEnds(), m.DeltaAtomStr())
	var tbl psstrings.StrTable = r
	if tbl.AtomText(k) != "key" || tbl.GetStr(w) != s.Get(w) {
		t.Fatalf("ModuleStringsFromDelta mismatch")
	}
	tbl = s
	if tbl.GetStr(lit) != "literal" {
		t.Fatalf("Strings as StrTable")
	}
}

func TestHostTextAndWriteNum(t *testing.T) {
	// Verify HostText decodes lone surrogates, doubled Mark, and adjacent surrogate escapes.
	loneHigh := psstrings.FromUnits([]uint16{0xD83D})
	loneLow := psstrings.FromUnits([]uint16{0xDE00})
	if got := psstrings.HostText(loneHigh + "a" + loneLow); got != "�a�" {
		t.Fatalf("HostText lone surrogates = %q", got)
	}
	if got := psstrings.HostText(loneHigh + loneLow); got != "😀" {
		t.Fatalf("HostText adjacent surrogate escapes = %q, want 😀", got)
	}
	if got := psstrings.HostText(psstrings.ExternalText("xU0010FFFFy")); got != "xU0010FFFFy" {
		t.Fatalf("HostText doubled Mark = %q", got)
	}

	// Verify WriteNum formatting across special values, integers, and scientific thresholds.
	cases := []struct {
		n    float64
		want string
	}{
		{0, "0"},
		{math.Copysign(0, -1), "0"},
		{42, "42"},
		{-9007199254740991, "-9007199254740991"},
		{math.NaN(), "NaN"},
		{math.Inf(1), "Infinity"},
		{math.Inf(-1), "-Infinity"},
		{1e-6, "0.000001"},
		{1e-7, "1e-7"},
		{1e21, "1e+21"},
	}
	for _, tc := range cases {
		var b stdstrings.Builder
		psstrings.WriteNum(&b, tc.n)
		if b.String() != tc.want {
			t.Fatalf("WriteNum(%v) = %q, want %q", tc.n, b.String(), tc.want)
		}
	}
}
