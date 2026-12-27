package vm

import (
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unsafe"
)

func TestLoneSurrogateEncoding(t *testing.T) {
	if HasMark("plain") || !HasMark("a"+string(LoneSurrogateMark)) {
		t.Fatal("HasMark misreports the sentinel")
	}
	hi := EncodeLoneSurrogate(0xD800)
	lo := EncodeLoneSurrogate(0xDFFF)
	if !HasMark(hi) || !HasMark(lo) {
		t.Fatal("encoded lone surrogates must carry the mark")
	}
	got := UnitsOf("a" + hi + "b" + lo)
	want := []uint16{'a', 0xD800, 'b', 0xDFFF}
	if !slices.Equal(got, want) {
		t.Fatalf("UnitsOf = %x, want %x", got, want)
	}

	// A doubled mark is a literal U+10FFFF; a trailing or unpaired mark stays literal.
	literal := []uint16{0xDBFF, 0xDFFF}
	doubled := string([]rune{LoneSurrogateMark, LoneSurrogateMark})
	if got := UnitsOf(doubled); !slices.Equal(got, literal) {
		t.Fatalf("doubled mark = %x, want %x", got, literal)
	}
	if got := UnitsOf(string(LoneSurrogateMark)); !slices.Equal(got, literal) {
		t.Fatalf("trailing mark = %x, want %x", got, literal)
	}
	if got := UnitsOf(string(LoneSurrogateMark) + "x"); !slices.Equal(got, append(literal, 'x')) {
		t.Fatalf("mark before ordinary rune = %x", got)
	}
	if got := UnitsOf("😀"); !slices.Equal(got, []uint16{0xD83D, 0xDE00}) {
		t.Fatalf("astral rune = %x", got)
	}
	if UnitsOf("") != nil {
		t.Fatal("empty string has no units")
	}
}

func TestDecodeUTF16Strict(t *testing.T) {
	s, ok := DecodeUTF16Strict([]uint16{'h', 'i', 0xD83D, 0xDE00})
	if !ok || s != "hi😀" {
		t.Fatalf("valid pair decoded as %q, %v", s, ok)
	}
	bad := [][]uint16{
		{0xD800},
		{0xD800, 'a'},
		{0xDC00},
		{'a', 0xDFFF, 'b'},
	}
	for _, units := range bad {
		if _, ok := DecodeUTF16Strict(units); ok {
			t.Errorf("DecodeUTF16Strict(%x) must fail", units)
		}
	}
	if s, ok := DecodeUTF16Strict(nil); !ok || s != "" {
		t.Fatal("empty input decodes to the empty string")
	}
	if StringFromUnits([]uint16{'o', 'k', 0xD83D, 0xDE00}) != "ok😀" {
		t.Fatal("StringFromUnits must decode pairs")
	}
	for _, units := range [][]uint16{{0xD83D}, {0xDE00, 'a'}, {0xDBFF, 0xDFFF}, {'a', 0xDE00, 0xD83D}} {
		if got := UnitsOf(StringFromUnits(units)); !slices.Equal(got, units) {
			t.Errorf("UnitsOf(StringFromUnits(%x)) = %x", units, got)
		}
	}
}

// TestStringsPairMarks checks that every way Strings stores text joins a
// marked high surrogate and a marked low surrogate into one code point, so
// equal UTF-16 sequences have one spelling.
func TestStringsPairMarks(t *testing.T) {
	var st Strings
	hi, lo := EncodeLoneSurrogate(0xD83D), EncodeLoneSurrogate(0xDE00)
	long := strings.Repeat("x", 40)
	cases := map[string]StrID{
		"alloc":  st.Alloc(hi + lo),
		"pair":   st.ConcatPair(st.Alloc(hi), st.Alloc(lo)),
		"rope":   st.ConcatPair(st.Alloc(long+hi), st.Alloc(lo)),
		"concat": st.ConcatTexts([]string{hi, lo}),
		"intern": st.AtomStr(st.Intern(hi + lo)),
	}
	for name, id := range cases {
		want := "😀"
		if name == "rope" {
			want = long + "😀"
		}
		if got := st.Get(id); got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
	if UnitLen(hi) != 1 || UnitLen("a😀") != 3 {
		t.Fatal("UnitLen must count UTF-16 units")
	}
}

// TestStringsFlattenShapes checks that flattening a rope gives its leaves in
// order whatever its shape, including a flattened operand whose paired marks
// shortened it below the length its parent recorded, and that a long append
// chain flattens without growing a walk stack.
func TestStringsFlattenShapes(t *testing.T) {
	// Build left deep, right deep and balanced ropes of long leaves.
	var st Strings
	leaf := func(i int) string { return strings.Repeat(string(rune('a'+i%26)), 40) }
	var want strings.Builder
	left, right := st.Alloc(leaf(0)), st.Alloc(leaf(199))
	want.WriteString(leaf(0))
	for i := 1; i < 200; i++ {
		left = st.ConcatPair(left, st.Alloc(leaf(i)))
		want.WriteString(leaf(i))
	}
	var rwant string
	for i := 199; i >= 0; i-- {
		rwant = leaf(i) + rwant
	}
	for i := 198; i >= 0; i-- {
		right = st.ConcatPair(st.Alloc(leaf(i)), right)
	}
	var parts []StrID
	for i := range 8 {
		parts = append(parts, st.Alloc(leaf(i)))
	}
	for len(parts) > 1 {
		var next []StrID
		for i := 0; i < len(parts); i += 2 {
			next = append(next, st.ConcatPair(parts[i], parts[i+1]))
		}
		parts = next
	}
	var bwant string
	for i := range 8 {
		bwant += leaf(i)
	}

	// A rope over an operand flattened with a pair joined falls back.
	hi, lo := EncodeLoneSurrogate(0xD83D), EncodeLoneSurrogate(0xDE00)
	inner := st.ConcatPair(st.Alloc(leaf(0)+hi), st.Alloc(lo))
	_ = st.Get(inner)
	outer := st.ConcatPair(inner, st.Alloc(leaf(1)))

	cases := []struct {
		name string
		id   StrID
		want string
	}{
		{"left", left, want.String()},
		{"right", right, rwant},
		{"balanced", parts[0], bwant},
		{"paired operand", outer, leaf(0) + "😀" + leaf(1)},
	}
	for _, c := range cases {
		if got := st.Get(c.id); got != c.want {
			t.Errorf("%s: got %d bytes, want %d", c.name, len(got), len(c.want))
		}
	}

	// A long append chain flattens with only the text buffer allocated.
	chain := st.Alloc(leaf(0))
	for i := 1; i < 5000; i++ {
		chain = st.ConcatPair(chain, st.Alloc(leaf(i)))
	}
	size := st.ByteLen(chain)
	allocs := testing.AllocsPerRun(1, func() {
		if _, ok := st.placeLeaves(chain, size); !ok {
			t.Fatal("an append chain must place its leaves")
		}
	})
	if allocs > 1 {
		t.Fatalf("flattening an append chain allocated %.0f times", allocs)
	}
}

func TestStringsTable(t *testing.T) {
	var st Strings // zero value: Intern must create the map lazily
	a := st.Intern("x")
	if st.Intern("x") != a || st.Text(a) != "x" {
		t.Fatal("interning must be idempotent")
	}
	b := st.Intern("y")
	if a == b || st.AtomStr(b) == st.AtomStr(a) {
		t.Fatal("different strings need different atoms")
	}
	if st.Text(Atom(999)) != "" || st.AtomStr(Atom(999)) != 0 || st.Get(StrID(999)) != "" {
		t.Fatal("out of range lookups must be empty")
	}
	id := st.Alloc("hello")
	if st.Get(id) != "hello" || st.ByteLen(id) != 5 {
		t.Fatal("Alloc must store its text")
	}
	if st.Get(st.ConcatTexts(nil)) != "" {
		t.Fatal("concatenating nothing gives the empty string")
	}
	if joined := st.ConcatTexts([]string{"hello", ", ", "world"}); st.Get(joined) != "hello, world" {
		t.Fatal("ConcatTexts must join its texts")
	}
	long := strings.Repeat("x", 100)
	if joined := st.ConcatTexts([]string{long, long}); st.Get(joined) != long+long {
		t.Fatal("ConcatTexts must join text past the short block")
	}
	if st.AtLimit(st.Len()+1) || !st.AtLimit(st.Len()) {
		t.Fatal("AtLimit must compare live slots with the limit")
	}
	st.free = append(st.free, 0)
	if st.AtLimit(st.Len()) {
		t.Fatal("freed slots do not count toward the limit")
	}
}

func TestPropTable(t *testing.T) {
	var pt PropTable
	for i := 0; i < 4; i++ {
		pt.Set(Atom(i), NumValue(float64(i)), PropDefault)
	}
	if p, ok := pt.Get(2); !ok || p.Value.Num != 2 {
		t.Fatal("linear lookup failed")
	}
	pt.Set(2, NumValue(20), PropDefault)
	if p, _ := pt.Get(2); p.Value.Num != 20 || len(pt.List) != 4 {
		t.Fatal("Set must update an existing property in place")
	}
	if _, ok := pt.Get(99); ok {
		t.Fatal("missing key found")
	}
	if !pt.Delete(99) {
		t.Fatal("deleting a missing key succeeds")
	}
	pt.PushNew(50, NumValue(1), PropWritable)
	if pt.Delete(50) {
		t.Fatal("non-configurable properties cannot be deleted")
	}
	if !pt.Delete(1) || len(pt.List) != 4 {
		t.Fatal("configurable delete failed")
	}

	// Past eight properties the table builds a hash index; it must stay consistent.
	for i := 100; i < 110; i++ {
		pt.PushNew(Atom(i), NumValue(float64(i)), PropDefault)
	}
	if pt.index == nil {
		t.Fatal("large tables must be indexed")
	}
	if p, ok := pt.Get(105); !ok || p.Value.Num != 105 {
		t.Fatal("indexed lookup failed")
	}
	if _, ok := pt.Get(1); ok {
		t.Fatal("deleted key must stay deleted")
	}
	if !pt.Delete(103) {
		t.Fatal("indexed delete failed")
	}
	if _, ok := pt.Get(103); ok {
		t.Fatal("indexed delete left the key")
	}
	for _, k := range []Atom{0, 2, 3, 50, 100, 104, 109} {
		p, ok := pt.Get(k)
		if !ok || p.Key != k {
			t.Fatalf("index out of sync for key %d", k)
		}
	}
	if pt.Delete(50) {
		t.Fatal("indexed non-configurable delete must fail")
	}
	if !pt.Delete(77) {
		t.Fatal("indexed delete of a missing key succeeds")
	}
}

func TestCanonicalMapKey(t *testing.T) {
	if CanonicalMapKey(NumValue(negZero)) != CanonicalMapKey(NumValue(0)) {
		t.Fatal("-0 and +0 must share a key")
	}
	nan1 := math.Float64frombits(0x7ff8000000000001)
	if CanonicalMapKey(NumValue(nan1)) != CanonicalMapKey(NumValue(math.NaN())) {
		t.Fatal("all NaNs must share a key")
	}
	if CanonicalMapKey(NumValue(1)) == CanonicalMapKey(NumValue(2)) {
		t.Fatal("distinct numbers must differ")
	}
	if CanonicalMapKey(BoolValue(true)) == CanonicalMapKey(BoolValue(false)) || CanonicalMapKey(BoolValue(true)) != CanonicalMapKey(BoolValue(true)) {
		t.Fatal("bool keys wrong")
	}
	if CanonicalMapKey(UndefValue()) == CanonicalMapKey(NullValue()) {
		t.Fatal("undefined and null must differ")
	}
	if CanonicalMapKey(UninitValue()).Kind != KindUninit || CanonicalMapKey(Value{Kind: ValueKind(42)}).Kind != ValueKind(42) {
		t.Fatal("other kinds keep their kind")
	}
	host := NewDefault()
	if CanonicalMapKey(host.BigVal(Big(new(big.Int).Lsh(big.NewInt(1), 70)))) != CanonicalMapKey(host.BigVal(Big(new(big.Int).Lsh(big.NewInt(1), 70)))) {
		t.Fatal("equal host BigInts must share a key")
	}
	if CanonicalMapKey(BigValue(3)) != (MapKey{Kind: KindBig, Bits: 3}) {
		t.Fatal("interned BigInts key by object")
	}
	if CanonicalMapKey(StrValue(4)) != (MapKey{Kind: KindStr, Bits: 4}) ||
		CanonicalMapKey(SymValue(4)) != (MapKey{Kind: KindSym, Bits: 4}) ||
		CanonicalMapKey(ObjValue(4)) != (MapKey{Kind: KindObj, Bits: 4}) {
		t.Fatal("id-based keys wrong")
	}

	v := NewDefault()
	if v.MapKey(v.StrVal("k")) != v.MapKey(v.StrVal("k")) {
		t.Fatal("Vm.MapKey must key strings by content")
	}
	interned := v.bigVal(big.NewInt(9))
	if v.MapKey(interned) != v.MapKey(v.BigVal(BigSmall(9))) {
		t.Fatal("Vm.MapKey must key BigInts by value")
	}
	if v.MapKey(NumValue(negZero)) != CanonicalMapKey(NumValue(0)) {
		t.Fatal("Vm.MapKey falls back to CanonicalMapKey")
	}
}

func TestOrderedMap(t *testing.T) {
	var m OrderedMap // zero value is usable
	key := func(n int) MapKey { return CanonicalMapKey(NumValue(float64(n))) }
	for i := 0; i < 20; i++ {
		m.Set(key(i), NumValue(float64(i)), NumValue(float64(i*10)))
	}
	m.Set(key(3), NumValue(3), NumValue(-3))
	if m.Len() != 20 {
		t.Fatalf("Len = %d", m.Len())
	}
	if v, ok := m.Get(key(3)); !ok || v.Num != -3 {
		t.Fatal("update in place failed")
	}
	if _, ok := m.Get(key(99)); ok || m.Has(key(99)) || !m.Has(key(0)) {
		t.Fatal("Has/Get wrong")
	}
	if m.Delete(key(99)) {
		t.Fatal("deleting a missing key reports false")
	}
	for i := 0; i < 15; i++ {
		if !m.Delete(key(i)) {
			t.Fatalf("Delete(%d) failed", i)
		}
	}
	if m.Len() != 5 || m.Has(key(0)) {
		t.Fatal("deletes not applied")
	}
	keys := m.LiveKeys()
	if len(keys) != 5 || keys[0].Num != 15 || keys[4].Num != 19 {
		t.Fatalf("LiveKeys = %+v", keys)
	}
	entries := m.LiveEntries()
	if len(entries) != 5 || entries[0].Val.Num != 150 {
		t.Fatalf("LiveEntries = %+v", entries)
	}

	// Iteration skips tombstones and stops at the end.
	pos := 0
	var seen []float64
	for {
		k, _, ok := m.NextEntry(&pos)
		if !ok {
			break
		}
		seen = append(seen, k.Num)
	}
	if !slices.Equal(seen, []float64{15, 16, 17, 18, 19}) {
		t.Fatalf("NextEntry visited %v", seen)
	}

	// The deletes compacted once most of the entries were tombstones.
	if m.entries.Len() != 9 {
		t.Fatalf("deletes left %d entries", m.entries.Len())
	}
	for i := 15; i < 20; i++ {
		if v, ok := m.Get(key(i)); !ok || v.Num != float64(i*10) {
			t.Fatalf("Get(%d) after compaction = %+v, %v", i, v, ok)
		}
	}

	m.Clear()
	if m.Len() != 0 || m.Has(key(15)) || len(m.LiveKeys()) != 0 {
		t.Fatal("Clear failed")
	}
	if _, _, ok := m.NextEntry(&pos); ok {
		t.Fatal("a cursor beyond a cleared map is done")
	}
	m.Set(key(1), NumValue(1), UndefValue())
	if k, _, ok := m.NextEntry(&pos); !ok || k.Num != 1 {
		t.Fatal("a cursor goes on to entries added after a clear")
	}
}

func TestOrderedMapCompactThresholds(t *testing.T) {
	m := NewOrderedMap()
	key := func(n int) MapKey { return CanonicalMapKey(NumValue(float64(n))) }
	// Small maps are never compacted.
	for i := 0; i < 10; i++ {
		m.Set(key(i), NumValue(float64(i)), UndefValue())
	}
	for i := 0; i < 9; i++ {
		m.Delete(key(i))
	}
	m.Compact()
	if m.entries.Len() != 10 {
		t.Fatal("maps of 16 or fewer slots are not compacted")
	}
	// Exactly half live: still not compacted.
	m = NewOrderedMap()
	for i := 0; i < 20; i++ {
		m.Set(key(i), NumValue(float64(i)), UndefValue())
	}
	for i := 0; i < 10; i++ {
		m.Delete(key(i))
	}
	m.Compact()
	if m.entries.Len() != 20 {
		t.Fatal("compaction needs more than half tombstones")
	}
	m.Delete(key(10))
	if m.entries.Len() != 9 {
		t.Fatalf("expected compaction to 9 entries, got %d", m.entries.Len())
	}
}

func TestBytesHelpers(t *testing.T) {
	b := &BytesData{Buf: []byte("abcdef"), Offset: 1, Length: 3}
	if string(b.Slice()) != "bcd" {
		t.Fatalf("Slice = %q", b.Slice())
	}
	b.Length = 99
	if string(b.Slice()) != "bcdef" {
		t.Fatal("Slice must clamp to the buffer")
	}
	for _, bad := range []BytesData{{Buf: []byte("ab"), Offset: -1, Length: 1}, {Buf: []byte("ab"), Length: 0}, {Buf: []byte("ab"), Offset: 3, Length: 1}} {
		if bad.Slice() != nil {
			t.Fatalf("Slice(%+v) must be nil", bad)
		}
	}
	u8 := []struct {
		n    float64
		want byte
	}{{math.NaN(), 0}, {math.Inf(1), 0}, {0, 0}, {255.9, 255}, {256, 0}, {-1, 255}, {300, 44}}
	for _, c := range u8 {
		if got := ToU8(c.n); got != c.want {
			t.Errorf("ToU8(%v) = %d, want %d", c.n, got, c.want)
		}
	}
	clamp := []struct {
		n    float64
		want uint8
	}{{math.NaN(), 0}, {-5, 0}, {300, 255}, {1.5, 2}, {2.5, 2}, {254.4, 254}}
	for _, c := range clamp {
		if got := ToUint8Clamp(c.n); got != c.want {
			t.Errorf("ToUint8Clamp(%v) = %d, want %d", c.n, got, c.want)
		}
	}
	if HexEncode([]byte{0xde, 0xad}) != "dead" {
		t.Fatal("HexEncode")
	}
	data := []byte{0xfb, 0xff, 0x01}
	if Base64Encode(data, false, true) != "+/8B" || Base64Encode(data, true, true) != "-_8B" {
		t.Fatal("Base64Encode alphabets")
	}
	if Base64Encode([]byte("a"), false, true) != "YQ==" || Base64Encode([]byte("a"), false, false) != "YQ" {
		t.Fatal("Base64Encode padding")
	}
	if got, err := Base64Decode("+/8B", false); err != nil || !slices.Equal(got, data) {
		t.Fatal("Base64Decode std")
	}
	if got, err := Base64Decode("-_8B", true); err != nil || !slices.Equal(got, data) {
		t.Fatal("Base64Decode url")
	}
	if _, err := Base64Decode("!!", false); err == nil {
		t.Fatal("Base64Decode must reject invalid input")
	}
	if got := Base64DecodeNode("aGVs bG8=ignored"); string(got) != "hello" {
		t.Fatalf("Base64DecodeNode = %q", got)
	}
	if got := Base64DecodeNode("YQ"); string(got) != "a" {
		t.Fatalf("two symbols = %q", got)
	}
	if got := Base64DecodeNode("YWI"); string(got) != "ab" {
		t.Fatalf("three symbols = %q", got)
	}
	if got := Base64DecodeNode("-_8B"); !slices.Equal(got, data) {
		t.Fatalf("url alphabet = %x", got)
	}
}

func TestBigNumExtras(t *testing.T) {
	if BigUnsigned(5).Sign() != 1 || BigUnsigned(math.MaxUint64).String() != "18446744073709551615" {
		t.Fatal("BigUnsigned")
	}
	if Big(nil).Sign() != 0 || BigSmall(-3).Sign() != -1 {
		t.Fatal("Sign")
	}
	huge := BigUnsigned(math.MaxUint64)
	if _, ok := huge.Int64(); ok {
		t.Fatal("huge values do not fit int64")
	}
	if n, ok := BigSmall(7).Int64(); !ok || n != 7 {
		t.Fatal("Int64")
	}
	if huge.Int().String() != huge.String() || BigSmall(4).Int().Int64() != 4 {
		t.Fatal("Int")
	}
	if huge.Low64() != math.MaxUint64 || BigSmall(-1).Low64() != math.MaxUint64 {
		t.Fatal("Low64")
	}
	if BigSmall(1).Cmp(BigSmall(2)) != -1 || BigSmall(2).Cmp(BigSmall(1)) != 1 || BigSmall(2).Cmp(BigSmall(2)) != 0 {
		t.Fatal("Cmp")
	}
	if BigToF64(huge) != 18446744073709551615.0 {
		t.Fatal("BigToF64")
	}
	if neg, mag := BigBytes(Big(new(big.Int).Neg(huge.Int()))); !neg || len(mag) != 8 {
		t.Fatal("BigBytes large")
	}
	for _, f := range []float64{math.NaN(), math.Inf(1), 1.5} {
		if _, ok := BigFromF64(f); ok {
			t.Errorf("BigFromF64(%v) must fail", f)
		}
	}
	if b, ok := BigFromF64(-12); !ok || b.String() != "-12" {
		t.Fatal("BigFromF64 small")
	}
	if b, ok := BigFromF64(1e20); !ok || b.String() != "100000000000000000000" {
		t.Fatal("BigFromF64 large")
	}
	parse := []struct {
		s    string
		want string
		ok   bool
	}{
		{"", "0", true},
		{"  42 ", "42", true},
		{"-17", "-17", true},
		{"0x1f", "31", true},
		{"0o17", "15", true},
		{"0b11", "3", true},
		{"-0x1", "", false},
		{"0x-1", "", false},
		{"1_0", "", false},
		{"1.5", "", false},
		{"abc", "", false},
	}
	for _, c := range parse {
		b, ok := ParseBig(c.s)
		if ok != c.ok || (ok && b.String() != c.want) {
			t.Errorf("ParseBig(%q) = %s, %v; want %s, %v", c.s, b.String(), ok, c.want, c.ok)
		}
	}
	if Float64ToFloat16(math.NaN()) != 0x7E00 || Float64ToFloat16(1e10) != 0x7C00 || Float64ToFloat16(65520) != 0x7C00 {
		t.Fatal("Float64ToFloat16 overflow/NaN")
	}
	if !math.IsNaN(Float16ToFloat64(0x7E00)) {
		t.Fatal("Float16ToFloat64 NaN")
	}
}

// TestShortTextKeepsEarlierText carves texts of every length up to past
// shortTextMax across several blocks and checks that each string made from
// one keeps its bytes as later carves fill the block and open new ones.
func TestShortTextKeepsEarlierText(t *testing.T) {
	var st Strings
	var made, want []string
	for i := range 3000 {
		n := 1 + i%(shortTextMax+8)
		b := st.shortText(n)
		if len(b) != n || cap(b) != n {
			t.Fatalf("carve %d: len %d cap %d, want %d", i, len(b), cap(b), n)
		}
		for j := range b {
			b[j] = byte('a' + (i+j)%26)
		}
		made = append(made, unsafe.String(&b[0], n))
		want = append(want, string(b))
	}
	for i := range made {
		if made[i] != want[i] {
			t.Fatalf("text %d changed to %q, want %q", i, made[i], want[i])
		}
	}
}

// TestKeyAtomCache checks that keyAtom answers a flat string's interned atom
// from its cache, leaves a rope and a text never interned unanswered, and
// forgets a string the mark did not reach, so a reused StrID never answers
// with the atom of the text it held before.
func TestKeyAtomCache(t *testing.T) {
	// A flat copy of an interned name finds its atom, twice.
	st := NewStrings()
	a := st.Intern("alpha")
	id := st.Alloc("alpha")
	for range 2 {
		if got, ok := st.keyAtom(id); !ok || got != a {
			t.Fatalf("keyAtom = %d, %v; want %d", got, ok, a)
		}
	}

	// A text never interned and a rope stay unanswered.
	if _, ok := st.keyAtom(st.Alloc("never")); ok {
		t.Fatal("a text never interned has no atom")
	}
	long := strings.Repeat("y", 100)
	st.Intern(long + long)
	if _, ok := st.keyAtom(st.ConcatPair(st.Alloc(long), st.Alloc(long))); ok {
		t.Fatal("a rope has no flat text to look up")
	}

	// A string the mark missed loses its slot; one it reached keeps it.
	live := liveSet{strs: make([]uint64, st.Len()/64+1)}
	st.dropKeyAtoms(&live)
	if e := st.keyAtoms[id&(keyAtomSlots-1)]; e.id != 0 {
		t.Fatal("dropKeyAtoms must forget an unreached string")
	}
	st.keyAtom(id)
	live.strs[id>>6] |= 1 << (id & 63)
	st.dropKeyAtoms(&live)
	if e := st.keyAtoms[id&(keyAtomSlots-1)]; e.id != id+1 || e.a != a {
		t.Fatal("dropKeyAtoms must keep a reached string")
	}
}

// TestAtomIndex checks that AtomIndex answers from the bit noteAtom sets
// when an atom is made, the same as parsing the atom's text, in a new
// table, a clone and a restored snapshot.
func TestAtomIndex(t *testing.T) {
	// Intern index and non index texts, past one bitset word.
	v := New(RunHost{}, Limits{}, NewStrings())
	texts := []string{"0", "7", "42", "4294967294", "4294967295", "01", "-1", "1.5", "1e3", "length", "", "9x"}
	for i := range 130 {
		texts = append(texts, strconv.Itoa(i*7), "k"+strconv.Itoa(i))
	}
	for _, s := range texts {
		v.Atoms.Intern(s)
	}

	// Every atom, symbols included, answers as its text parses.
	check := func(name string, st *Strings) {
		t.Helper()
		for a := range Atom(len(st.AtomStrs)) {
			want, wantOK := arrayIndex(st.Text(a))
			wantOK = wantOK && !IsSymbolAtom(a)
			if got, ok := st.AtomIndex(a); ok != wantOK || got != want && ok {
				t.Fatalf("%s: AtomIndex(%d %q) = %d, %v; want %d, %v", name, a, st.Text(a), got, ok, want, wantOK)
			}
		}
	}
	check("interned", &v.Atoms)
	clone := v.Atoms.clone()
	check("clone", &clone)

	// A restored table rebuilds the bits from its atom texts.
	blob, err := v.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	r := New(RunHost{}, Limits{}, NewStrings())
	if err := r.RestoreSnapshot(blob, nil); err != nil {
		t.Fatal(err)
	}
	if len(r.Atoms.indexAtoms) == 0 {
		t.Fatal("restore must rebuild the index atom bits")
	}
	check("restored", &r.Atoms)
}

func BenchmarkBase64NodeAndRaw(b *testing.B) {
	raw := make([]byte, 192)
	for i := range raw {
		raw[i] = byte(i * 37)
	}
	encoded := Base64Encode(raw, false, true)
	b.Run("DecodeNode256", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			_ = Base64DecodeNode(encoded)
		}
	})
	b.Run("EncodeRawURL", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			_ = Base64Encode(raw, true, false)
		}
	})
}
