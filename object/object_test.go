package object

import (
	"errors"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/value"
)

// Prop

func TestPropValueAndSlot(t *testing.T) {
	p := NewProp(7, value.NumVal(1.5), FlagDefault)
	if p.Key != 7 || p.Flags != FlagDefault {
		t.Fatalf("key/flags = %d/%d", p.Key, p.Flags)
	}
	if got := p.Value(); got != value.NumVal(1.5) {
		t.Fatalf("Value = %v", got)
	}
	p.SetValue(value.ObjVal(3))
	if got := p.Value(); got != value.ObjVal(3) {
		t.Fatalf("after SetValue = %v", got)
	}
	if p.Slot() != value.Pack(value.ObjVal(3)) {
		t.Fatalf("Slot mismatch")
	}
	p.SetSlot(value.SlotTrue)
	if got := p.Value(); got != value.BoolVal(true) {
		t.Fatalf("after SetSlot = %v", got)
	}
}

func TestFlagValues(t *testing.T) {
	if FlagDefault != 3 || FlagHidden != 2 || FlagFixed != 4 || FlagAccessor != 8 || FlagPendingStack != 16 {
		t.Fatal("property flags changed")
	}
	if FlagNonExtensible != 1 || FlagFrozen != 2 || FlagSealed != 4 || FlagNameDeleted != 8 ||
		FlagLengthDeleted != 16 || FlagSparse != 32 || FlagNotCallback != 64 || FlagAccessors != 128 {
		t.Fatal("object flags changed")
	}
	if SymLast != SymToPrimitive || SymIterator != 0 {
		t.Fatal("symbol atoms changed")
	}
}

// Items

func TestItemsCopyOnWrite(t *testing.T) {
	base := []Prop{NewProp(1, value.NumVal(1), FlagDefault), NewProp(2, value.NumVal(2), FlagDefault)}
	it := NewSharedItems(base)
	if !it.IsShared() || it.Len() != 2 || it.capacity() != 0 {
		t.Fatalf("shared items: shared=%v len=%d", it.IsShared(), it.Len())
	}

	// Clones of shared items still share.
	c := it.Clone()
	if !c.IsShared() || &c.Slice()[0] != &base[0] {
		t.Fatal("clone of shared items should share")
	}

	// The first write copies.
	own := it.Own()
	(*own)[0].SetValue(value.NumVal(99))
	if it.IsShared() {
		t.Fatal("Own should leave items owned")
	}
	if base[0].Value() != value.NumVal(1) {
		t.Fatal("write through Own changed the shared slice")
	}
	if it.Slice()[0].Value() != value.NumVal(99) {
		t.Fatal("write through Own was lost")
	}

	// Clones of owned items are independent.
	o := NewOwnItems([]Prop{NewProp(5, value.Undef(), 0)})
	oc := o.Clone()
	(*oc.Own())[0].Key = 6
	if o.Slice()[0].Key != 5 || o.IsShared() {
		t.Fatal("clone of owned items should be independent")
	}
}

// Props

func TestPropsSmall(t *testing.T) {
	var p Props
	p.PushNew(1, value.NumVal(10), FlagDefault)
	if cap(p.Items.Slice()) != 2 {
		t.Fatalf("first allocation cap = %d, want 2", cap(p.Items.Slice()))
	}
	p.Insert(2, value.NumVal(20), FlagHidden)
	p.Insert(1, value.NumVal(11), FlagFixed)
	if p.Len() != 2 || p.index != nil {
		t.Fatalf("len=%d indexed=%v", p.Len(), p.index != nil)
	}
	if v, ok := p.Get(1); !ok || v != value.NumVal(11) {
		t.Fatalf("Get(1) = %v, %v", v, ok)
	}
	if pr, ok := p.Prop(1); !ok || pr.Flags != FlagDefault {
		t.Fatalf("Insert on existing key must keep flags: %+v", pr)
	}
	if pr, ok := p.Prop(2); !ok || pr.Flags != FlagHidden {
		t.Fatalf("Prop(2) = %+v, %v", pr, ok)
	}
	if _, ok := p.Get(3); ok {
		t.Fatal("Get(3) should miss")
	}
	if i, ok := p.Find(2); !ok || i != 1 {
		t.Fatalf("Find(2) = %d, %v", i, ok)
	}
}

// keysOf returns the property keys in order.
func keysOf(p *Props) []Atom {
	var out []Atom
	for _, pr := range p.Items.Slice() {
		out = append(out, pr.Key)
	}
	return out
}

// checkIndex verifies the index agrees with the items.
func checkIndex(t *testing.T, p *Props) {
	t.Helper()
	if p.index == nil {
		return
	}
	if len(p.index) != p.Len() {
		t.Fatalf("index has %d keys for %d props", len(p.index), p.Len())
	}
	for i, pr := range p.Items.Slice() {
		if p.index[pr.Key] != uint32(i) {
			t.Fatalf("index[%d] = %d, want %d", pr.Key, p.index[pr.Key], i)
		}
	}
}

func TestPropsIndexed(t *testing.T) {
	var p Props
	for k := Atom(0); k < indexThreshold; k++ {
		p.PushNew(k, value.NumVal(float64(k)), FlagDefault)
	}
	if p.index != nil {
		t.Fatal("index built at threshold")
	}
	p.PushNew(100, value.NumVal(100), FlagDefault)
	if p.index == nil {
		t.Fatal("index not built above threshold")
	}
	checkIndex(t, &p)
	for k := Atom(0); k < indexThreshold; k++ {
		if v, ok := p.Get(k); !ok || v != value.NumVal(float64(k)) {
			t.Fatalf("Get(%d) = %v, %v", k, v, ok)
		}
	}

	// Removal and insertion keep the index consistent.
	if !p.Remove(3) || p.Remove(3) {
		t.Fatal("Remove(3) twice")
	}
	checkIndex(t, &p)
	p.InsertBefore(5, 200, value.NumVal(200), FlagDefault)
	checkIndex(t, &p)
	if i, _ := p.Find(200); i+1 != mustFind(t, &p, 5) {
		t.Fatal("InsertBefore placed key wrongly")
	}
	p.PushNew(201, value.Null(), FlagHidden)
	checkIndex(t, &p)
	if v, ok := p.Get(201); !ok || v != value.Null() {
		t.Fatal("Get(201) after PushNew")
	}
}

// mustFind returns key's position or fails.
func mustFind(t *testing.T, p *Props, key Atom) int {
	t.Helper()
	i, ok := p.Find(key)
	if !ok {
		t.Fatalf("key %d missing", key)
	}
	return i
}

func TestPropsInsertBefore(t *testing.T) {
	var p Props
	p.PushNew(1, value.Undef(), FlagDefault)
	p.PushNew(3, value.Undef(), FlagDefault)
	p.InsertBefore(3, 2, value.Undef(), FlagDefault)
	p.InsertBefore(99, 4, value.Undef(), FlagDefault)
	if got := keysOf(&p); !slices.Equal(got, []Atom{1, 2, 3, 4}) {
		t.Fatalf("keys = %v", got)
	}

	// Crossing the threshold via InsertBefore builds the index.
	for k := Atom(10); p.Len() <= indexThreshold; k++ {
		p.InsertBefore(1, k, value.Undef(), FlagDefault)
	}
	if p.index == nil {
		t.Fatal("InsertBefore past threshold should index")
	}
	checkIndex(t, &p)
}

func TestPropsRemove(t *testing.T) {
	var p Props
	for k := Atom(1); k <= 4; k++ {
		p.PushNew(k, value.NumVal(float64(k)), FlagDefault)
	}
	if !p.Remove(2) || p.Remove(9) {
		t.Fatal("Remove results")
	}
	if got := keysOf(&p); !slices.Equal(got, []Atom{1, 3, 4}) {
		t.Fatalf("keys = %v", got)
	}
}

func TestPropsDefineField(t *testing.T) {
	// Fast path on a pre-sized object.
	var p Props
	p.ReserveExact(3)
	if cap(p.Items.Slice()) != 3 {
		t.Fatalf("ReserveExact cap = %d", cap(p.Items.Slice()))
	}
	p.DefineField(1, value.NumVal(1))
	p.DefineField(2, value.NumVal(2))
	(*p.Items.Own())[0].Flags = FlagFixed
	p.DefineField(1, value.NumVal(10))
	if pr, _ := p.Prop(1); pr.Flags != FlagDefault || pr.Value() != value.NumVal(10) {
		t.Fatalf("DefineField must reset flags and value: %+v", pr)
	}

	// Slow path: full capacity, shared items, and indexed props.
	p.DefineField(3, value.NumVal(3))
	p.DefineField(4, value.NumVal(4))
	if got := keysOf(&p); !slices.Equal(got, []Atom{1, 2, 3, 4}) {
		t.Fatalf("keys = %v", got)
	}
	shared := p.Shared()
	shared.DefineField(2, value.NumVal(22))
	if v, _ := p.Get(2); v != value.NumVal(2) {
		t.Fatal("DefineField on shared props changed the original")
	}
	if v, _ := shared.Get(2); v != value.NumVal(22) {
		t.Fatal("DefineField on shared props was lost")
	}
	var big Props
	for k := Atom(0); k < 20; k++ {
		big.DefineField(k, value.NumVal(float64(k)))
	}
	big.DefineField(5, value.Null())
	checkIndex(t, &big)
	if v, _ := big.Get(5); v != value.Null() || big.Len() != 20 {
		t.Fatal("DefineField on indexed props")
	}
}

func TestPropsSharedAndClone(t *testing.T) {
	var p Props
	for k := Atom(0); k < 15; k++ {
		p.PushNew(k, value.NumVal(float64(k)), FlagDefault)
	}

	// Shared reads in place and copies on write, index included.
	s := p.Shared()
	if !s.Items.IsShared() || &s.Items.Slice()[0] != &p.Items.Slice()[0] {
		t.Fatal("Shared should read in place")
	}
	s.Insert(0, value.Null(), FlagDefault)
	s.Remove(14)
	if v, _ := p.Get(0); v != value.NumVal(0) || p.Len() != 15 {
		t.Fatal("writes to shared props leaked to the original")
	}
	checkIndex(t, &p)
	checkIndex(t, &s)

	// Clone of owned props is independent.
	c := p.Clone()
	c.Insert(1, value.Null(), FlagDefault)
	c.PushNew(50, value.Null(), FlagDefault)
	if v, _ := p.Get(1); v != value.NumVal(1) {
		t.Fatal("clone shares storage")
	}
	if _, ok := p.Get(50); ok {
		t.Fatal("clone shares index")
	}

	// Clone of shared props stays shared.
	if sc := s.Clone(); sc.Items.IsShared() {
		t.Fatal("s was written, so it should be owned")
	}
	cs := p.Shared()
	if cc := cs.Clone(); !cc.Items.IsShared() {
		t.Fatal("clone of shared props should stay shared")
	}
}

func TestPropsFromItems(t *testing.T) {
	var items []Prop
	for k := Atom(0); k < 14; k++ {
		items = append(items, NewProp(k, value.NumVal(float64(k)), FlagHidden))
	}
	p := PropsFromItems(items)
	if p.Len() != 14 || p.index == nil {
		t.Fatalf("len=%d indexed=%v", p.Len(), p.index != nil)
	}
	checkIndex(t, &p)
	if pr, ok := p.Prop(13); !ok || pr.Flags != FlagHidden || pr.Value() != value.NumVal(13) {
		t.Fatalf("Prop(13) = %+v", pr)
	}
	if e := PropsFromItems(nil); e.Len() != 0 {
		t.Fatal("empty PropsFromItems")
	}
}

// NsPath and PushMember

func TestNsPath(t *testing.T) {
	if !(NsPath{Parent: NsPathRoot, Name: 1}).IsRoot() {
		t.Fatal("root path not root")
	}
	if (NsPath{Parent: 0, Name: 1}).IsRoot() {
		t.Fatal("child path is root")
	}
	if NsPathRoot != math.MaxUint32 {
		t.Fatal("NsPathRoot")
	}
}

// member renders PushMember onto a prefix.
func member(key HostString) string {
	var b strings.Builder
	b.WriteString("ns")
	PushMember(&b, key)
	return b.String()
}

func TestPushMember(t *testing.T) {
	tests := []struct {
		key  HostString
		want string
	}{
		{HostStringFromString("foo"), "ns.foo"},
		{HostStringFromString("_a$1"), "ns._a$1"},
		{HostStringFromString("$"), "ns.$"},
		{HostStringFromString("1abc"), "ns[\"1abc\"]"},
		{HostStringFromString(""), "ns[\"\"]"},
		{HostStringFromString("a-b"), "ns[\"a-b\"]"},
		{HostStringFromString("é"), "ns[\"é\"]"},
		{HostStringFromString("q\"\\"), "ns[\"q\\\"\\\\\"]"},
		{HostStringFromString("\b\f\n\r\t"), "ns[\"\\b\\f\\n\\r\\t\"]"},
		{HostStringFromString("\x00\x1f"), "ns[\"\\u0000\\u001f\"]"},
		{HostStringFromString("😀"), "ns[\"😀\"]"},
		{HostStringFromUTF16([]uint16{'a', 0xd83d, 0xde00}), "ns[\"a😀\"]"},
		{HostStringFromUTF16([]uint16{'x', 'y'}), "ns.xy"},
		{HostStringFromUTF16([]uint16{0xd800}), "ns[\"\\ud800\"]"},
		{HostStringFromUTF16([]uint16{'a', 0xdfff, '\n'}), "ns[\"a\\udfff\\n\"]"},
		{HostStringFromUTF16([]uint16{0xdbff, 'b', 0xd83d, 0xde00}), "ns[\"\\udbffb😀\"]"},
	}
	for _, tc := range tests {
		if got := member(tc.key); got != tc.want {
			t.Errorf("PushMember(%+v) = %q, want %q", tc.key, got, tc.want)
		}
	}
}

func TestHostString(t *testing.T) {
	if s, ok := HostStringFromUTF16([]uint16{'h', 'i'}).AsString(); !ok || s != "hi" {
		t.Fatalf("AsString = %q, %v", s, ok)
	}
	if _, ok := HostStringFromUTF16([]uint16{0xdc00}).AsString(); ok {
		t.Fatal("lone surrogate should not be a string")
	}
	ref := NsRef{Root: 3, Keys: []HostString{HostStringFromString("a")}}
	if ref.Root != 3 || len(ref.Keys) != 1 {
		t.Fatal("NsRef")
	}
}

// Obj

func TestNewObj(t *testing.T) {
	proto := value.Id(4)
	o := NewObj(&proto, &KindOrdinary{})
	if o.Proto == nil || *o.Proto != 4 || o.Contained || o.Flags != 0 || o.Visit != 0 || o.Props.Len() != 0 {
		t.Fatalf("NewObj = %+v", o)
	}
	c := NewObjContained(nil, &KindArray{}, true)
	if c.Proto != nil || !c.Contained {
		t.Fatalf("NewObjContained = %+v", c)
	}
}

func TestIsCallable(t *testing.T) {
	tests := []struct {
		kind Kind
		want bool
	}{
		{&KindClosure{Closure: &Closure{}}, true},
		{&KindNative{}, true},
		{&KindBound{}, true},
		{&KindNamespace{Path: NsPath{Parent: NsPathRoot}}, false},
		{&KindNamespace{Path: NsPath{Parent: 2}}, true},
		{&KindOrdinary{}, false},
		{&KindArray{}, false},
		{&KindPromise{}, false},
	}
	for _, tc := range tests {
		o := NewObj(nil, tc.kind)
		if got := o.IsCallable(); got != tc.want {
			t.Errorf("IsCallable(%T) = %v, want %v", tc.kind, got, tc.want)
		}
	}
}

func TestCloneBase(t *testing.T) {
	proto := value.Id(1)
	o := NewObj(&proto, &KindArray{Items: []value.Value{value.NumVal(1)}})
	o.Flags = FlagFrozen
	o.Visit = 9
	o.Props.PushNew(1, value.NumVal(1), FlagDefault)

	c := o.CloneBase()
	if !c.Contained || c.Visit != 0 || c.Flags != FlagFrozen || *c.Proto != 1 || c.Proto == o.Proto {
		t.Fatalf("CloneBase = %+v", c)
	}
	if !c.Props.Items.IsShared() {
		t.Fatal("CloneBase props should be shared")
	}
	arr := c.Kind.(*KindArray)
	arr.Items[0] = value.Null()
	if o.Kind.(*KindArray).Items[0] != value.NumVal(1) {
		t.Fatal("CloneBase shares array items")
	}

	// Each supported kind clones.
	for _, k := range []Kind{
		&KindOrdinary{}, &KindNative{Name: 3, Length: 2, Ctor: true, Fast: FastMathImul},
		&KindAccessor{Accessor: &Accessor{Get: value.ObjVal(1)}}, &KindNamespace{Path: NsPath{Parent: 1, Name: 2}},
		&KindError{}, &KindDate{Time: 5},
	} {
		src := NewObj(nil, k)
		got := src.CloneBase()
		// Zero-size kinds may share an address, so skip identity for them.
		if _, empty := k.(*KindOrdinary); !empty && got.Kind == k {
			t.Errorf("CloneBase(%T) reused the kind", k)
		}
	}
	native := NewObj(nil, &KindNative{Name: 3, Fast: FastMathImul})
	n := native.CloneBase()
	if nk := n.Kind.(*KindNative); nk.Name != 3 || nk.Fast != FastMathImul {
		t.Fatalf("native clone = %+v", nk)
	}

	// Other kinds panic.
	defer func() {
		if recover() == nil {
			t.Fatal("CloneBase of a Map should panic")
		}
	}()
	m := NewObj(nil, &KindMap{Map: NewOrderedMap()})
	m.CloneBase()
}

func TestCloneBootValid(t *testing.T) {
	mp := NewOrderedMap()
	mp.Set(MapKeyNumVal(1), value.NumVal(1), value.NumVal(2))
	offset := uint32(12)
	kinds := []Kind{
		&KindOrdinary{}, &KindArray{Items: []value.Value{value.NumVal(1)}}, &KindArguments{},
		&KindClosure{Closure: &Closure{Proto: &FuncProto{Name: "f"}, Upvals: []uint32{1}}},
		&KindNative{}, &KindBound{Args: []value.Value{value.Null()}},
		&KindError{Failure: &Failure{Kind: "TypeError", Message: "m", Offset: &offset}},
		&KindPromise{Data: &PromiseData{State: PromiseState{Kind: PromiseFulfilled, Value: value.NumVal(1)}, Thrown: &Thrown{Source: 2}}},
		&KindMap{Map: mp}, &KindSet{Map: NewOrderedMap()}, &KindWeakMap{Map: NewOrderedMap()}, &KindWeakSet{Map: NewOrderedMap()},
		&KindGenerator{State: GenState{Kind: GenDone}},
		&KindArrayIter{Target: 1, Pos: 2, Kind: IterEntries}, &KindMapIter{Pos: math.MaxUint64},
		&KindStrIter{S: 1}, &KindListIter{Items: []value.Value{value.Undef()}},
		&KindNamespace{}, &KindHostItems{}, &KindResolvers{Promise: 2, Done: true},
		&KindCombinator{Combinator: &Combinator{Kind: CombAny, Values: []value.Value{value.Null()}, Remaining: 1}},
		&KindRegExp{Data: &Payload{Data: "re"}}, &KindDate{Time: 1}, &KindBytes{}, &KindStorage{Bytes: []byte{1}},
		&KindTextDecoder{}, &KindIterHelper{}, &KindUrl{Data: &UrlData{URL: "http://x/"}},
		&KindSearchParams{Data: &SearchParamsData{List: [][2]string{{"a", "b"}}}},
		&KindHeaders{Data: &HeaderList{List: [][2]string{{"k", "v"}}}},
		&KindExoticIter{}, &KindAsyncFromSync{Sync: 1}, &KindAccessor{Accessor: &Accessor{}}, &KindBigInt{},
	}
	for _, k := range kinds {
		o := NewObjContained(nil, k, true)
		o.Visit = 3
		o.Props.PushNew(1, value.NumVal(1), FlagDefault)
		c, err := o.CloneBoot()
		if err != nil {
			t.Fatalf("CloneBoot(%T): %v", k, err)
		}
		_, empty := k.(*KindOrdinary)
		if (!empty && c.Kind == k) || !c.Contained || c.Visit != 0 || c.Props.Items.IsShared() {
			t.Errorf("CloneBoot(%T) = %+v", k, c)
		}
	}

	// Deep copies stay independent.
	o := NewObj(nil, &KindMap{Map: mp})
	c, _ := o.CloneBoot()
	c.Kind.(*KindMap).Map.Set(MapKeyNumVal(2), value.NumVal(2), value.Undef())
	if mp.Live != 1 {
		t.Fatal("CloneBoot shares the map")
	}
	e := NewObj(nil, &KindError{Failure: &Failure{Offset: &offset}})
	ce, _ := e.CloneBoot()
	*ce.Kind.(*KindError).Failure.Offset = 99
	if offset != 12 {
		t.Fatal("CloneBoot shares the failure offset")
	}
	cl := &Closure{Proto: &FuncProto{Name: "g"}}
	cc, _ := (&Obj{Kind: &KindClosure{Closure: cl}}).CloneBoot()
	if got := cc.Kind.(*KindClosure).Closure; got == cl || got.Proto != cl.Proto {
		t.Fatal("closure clone must copy the closure and share its prototype")
	}
}

func TestCloneBootRejected(t *testing.T) {
	tests := []struct {
		kind Kind
		err  error
	}{
		{&KindPromise{Data: &PromiseData{Reactions: []Reaction{{}}}}, ErrBootPendingReactions},
		{&KindGenerator{State: GenState{Kind: GenSuspended, Frame: &SavedFrame{}}}, ErrBootActive},
		{&KindGenerator{State: GenState{Kind: GenRunning, Frame: &SavedFrame{}}}, ErrBootActive},
		{&KindCross{}, ErrBootActive},
		{&KindAsyncGenerator{Gen: &AsyncGen{Phase: AsyncPhaseCompleted}}, ErrBootActive},
	}
	for _, tc := range tests {
		o := NewObj(nil, tc.kind)
		if _, err := o.CloneBoot(); !errors.Is(err, tc.err) {
			t.Errorf("CloneBoot(%T) err = %v, want %v", tc.kind, err, tc.err)
		}
	}
}

func TestCompanionClones(t *testing.T) {
	var f *Failure
	var th *Thrown
	var cl *Closure
	var cb *Combinator
	if f.Clone() != nil || th.Clone() != nil || cl.Clone() != nil || cb.Clone() != nil {
		t.Fatal("nil clones should be nil")
	}
	trace := "at x"
	orig := &Thrown{Trace: &trace}
	c := orig.Clone()
	*c.Trace = "changed"
	if trace != "at x" {
		t.Fatal("Thrown.Clone shares trace")
	}
	comb := &Combinator{Values: []value.Value{value.NumVal(1)}}
	cc := comb.Clone()
	cc.Values[0] = value.Null()
	if comb.Values[0] != value.NumVal(1) {
		t.Fatal("Combinator.Clone shares values")
	}
}

// MapKey and OrderedMap

func TestMapKeyNormalization(t *testing.T) {
	if MapKeyNumVal(math.Copysign(0, -1)) != MapKeyNumVal(0) {
		t.Fatal("-0 != +0")
	}
	if MapKeyNumBits(math.Float64bits(math.Copysign(0, -1))) != MapKeyNumVal(0) {
		t.Fatal("-0 bits != +0")
	}
	if MapKeyNumVal(math.NaN()) != MapKeyNumBits(0x7ff8000000000001) || MapKeyNumVal(math.NaN()).Bits != 0x7ff8000000000000 {
		t.Fatal("NaN keys differ")
	}
	if MapKeyStrVal(1) == MapKeyObjVal(1) || MapKeyBoolVal(true) == MapKeyBoolVal(false) || MapKeyUndefVal() == MapKeyNullVal() {
		t.Fatal("distinct keys compare equal")
	}
	if MapKeySymVal(2) != MapKeySymVal(2) {
		t.Fatal("equal keys compare unequal")
	}
}

func TestOrderedMapBasics(t *testing.T) {
	m := NewOrderedMap()
	negZero := math.Copysign(0, -1)
	m.Set(MapKeyNumVal(negZero), value.NumVal(negZero), value.NumVal(1))
	m.Set(MapKeyStrVal(5), value.StrVal(5), value.NumVal(2))
	m.Set(MapKeyNumVal(math.NaN()), value.NumVal(math.NaN()), value.NumVal(3))

	// -0 is stored as +0, and both find it.
	k, _, _ := m.NextEntry(new(uint64))
	if math.Signbit(k.Num) {
		t.Fatal("-0 key not normalized")
	}
	if v, ok := m.Get(MapKeyNumVal(0)); !ok || v != value.NumVal(1) {
		t.Fatal("Get(+0)")
	}
	if !m.Has(MapKeyNumVal(math.NaN())) {
		t.Fatal("NaN key missing")
	}

	// Update keeps position.
	m.Set(MapKeyStrVal(5), value.StrVal(5), value.NumVal(20))
	if v, _ := m.Get(MapKeyStrVal(5)); v != value.NumVal(20) || m.Live != 3 || m.End() != 3 {
		t.Fatal("update")
	}

	// Delete.
	if !m.Delete(MapKeyStrVal(5)) || m.Delete(MapKeyStrVal(5)) || m.Has(MapKeyStrVal(5)) || m.Live != 2 {
		t.Fatal("delete")
	}
	if _, ok := m.Get(MapKeyStrVal(5)); ok {
		t.Fatal("Get after delete")
	}
	var vals []value.Value
	for _, v := range m.Iter() {
		vals = append(vals, v)
	}
	if !slices.Equal(vals, []value.Value{value.NumVal(1), value.NumVal(3)}) {
		t.Fatalf("Iter = %v", vals)
	}
	if len(m.Slots()) != 3 || m.Slots()[1].Live {
		t.Fatal("Slots should keep the tombstone")
	}

	// Clear continues positions.
	m.Clear()
	if m.Live != 0 || m.Has(MapKeyNumVal(0)) || m.End() != 3 || len(m.Slots()) != 0 {
		t.Fatal("clear")
	}
	m.Set(MapKeyNullVal(), value.Null(), value.Undef())
	var pos []uint64
	for e := range m.Positioned() {
		pos = append(pos, e.Pos)
	}
	if !slices.Equal(pos, []uint64{3}) {
		t.Fatalf("positions after clear = %v", pos)
	}

	// A zero-value map works too.
	var z OrderedMap
	if z.Has(MapKeyNullVal()) || z.Delete(MapKeyNullVal()) {
		t.Fatal("zero map")
	}
	z.Set(MapKeyNullVal(), value.Null(), value.NumVal(1))
	if v, ok := z.Get(MapKeyNullVal()); !ok || v != value.NumVal(1) {
		t.Fatal("zero map set")
	}
}

func TestOrderedMapPositionedEndAndIterStop(t *testing.T) {
	m := NewOrderedMap()
	for n := range 5 {
		k, v := key(uint64(n))
		m.Set(k, v, v)
	}
	m.Delete(mk(1))
	m.Delete(mk(3))
	var got []PositionedEntry
	for e := range m.Positioned() {
		got = append(got, e)
	}
	want := []uint64{0, 2, 4}
	if len(got) != 3 {
		t.Fatalf("Positioned = %v", got)
	}
	for i, e := range got {
		if e.Pos != want[i] || e.Key.Num != float64(want[i]) {
			t.Fatalf("Positioned[%d] = %+v", i, e)
		}
	}
	if m.End() != 5 {
		t.Fatalf("End = %d", m.End())
	}

	// Early stop in iterators.
	count := 0
	for range m.Iter() {
		count++
		break
	}
	for range m.Positioned() {
		count++
		break
	}
	if count != 2 {
		t.Fatal("iterators ignored break")
	}
}

func TestOrderedMapClone(t *testing.T) {
	m := NewOrderedMap()
	m.Set(MapKeyNumVal(1), value.NumVal(1), value.NumVal(1))
	m.Set(MapKeyNumVal(2), value.NumVal(2), value.NumVal(2))
	c := m.Clone()
	c.Set(MapKeyNumVal(1), value.NumVal(1), value.Null())
	c.Delete(MapKeyNumVal(2))
	if v, _ := m.Get(MapKeyNumVal(1)); v != value.NumVal(1) || !m.Has(MapKeyNumVal(2)) || m.Live != 2 {
		t.Fatal("clone shares state")
	}
	var nilMap *OrderedMap
	if nilMap.Clone() != nil {
		t.Fatal("nil clone")
	}
}

func TestRestoreOrderedMap(t *testing.T) {
	entries := []PositionedEntry{
		{Pos: 2, Key: value.NumVal(1), Val: value.NumVal(10)},
		{Pos: 5, Key: value.NumVal(2), Val: value.NumVal(20)},
	}
	keys := []MapKey{MapKeyNumVal(1), MapKeyNumVal(2)}
	m, ok := RestoreOrderedMap(9, entries, keys)
	if !ok || m.Live != 2 || m.End() != 9 || m.sparse == nil {
		t.Fatalf("restore: ok=%v", ok)
	}
	if v, _ := m.Get(MapKeyNumVal(2)); v != value.NumVal(20) {
		t.Fatal("restored Get")
	}
	at := uint64(3)
	if k, _, ok := m.NextEntry(&at); !ok || k != value.NumVal(2) || at != 6 {
		t.Fatalf("NextEntry from 3: %v %v at=%d", k, ok, at)
	}
	m.Set(MapKeyNumVal(3), value.NumVal(3), value.Undef())
	var pos []uint64
	for e := range m.Positioned() {
		pos = append(pos, e.Pos)
	}
	if !slices.Equal(pos, []uint64{2, 5, 9}) {
		t.Fatalf("positions = %v", pos)
	}

	// Dense positions need no sparse table.
	d, ok := RestoreOrderedMap(7, []PositionedEntry{{Pos: 5}, {Pos: 6}}, []MapKey{MapKeyNumVal(0), MapKeyNumVal(1)})
	if !ok || d.sparse != nil || d.base != 5 {
		t.Fatal("dense restore")
	}
	e, ok := RestoreOrderedMap(4, nil, nil)
	if !ok || e.End() != 4 || e.Live != 0 {
		t.Fatal("empty restore")
	}

	// Invalid inputs.
	if _, ok := RestoreOrderedMap(9, []PositionedEntry{{Pos: 3}, {Pos: 3}}, nil); ok {
		t.Fatal("equal positions accepted")
	}
	if _, ok := RestoreOrderedMap(9, []PositionedEntry{{Pos: 4}, {Pos: 3}}, nil); ok {
		t.Fatal("decreasing positions accepted")
	}
	if _, ok := RestoreOrderedMap(3, []PositionedEntry{{Pos: 3}}, nil); ok {
		t.Fatal("position at end accepted")
	}
}

func TestCompactBeforeGrowing(t *testing.T) {
	m := NewOrderedMap()
	for n := range 64 {
		k, v := key(uint64(n))
		m.Set(k, v, v)
	}
	m.entries = slices.Clip(m.entries)

	// Tombstone all but a few, as a weak sweep would, without the delete threshold.
	for n := 0; n < 60; n++ {
		m.entries[n] = MapEntry{}
		delete(m.index, mk(uint64(n)))
		m.Live--
	}
	m.CompactBeforeGrowing()
	if len(m.entries) != 4 || m.Live != 4 {
		t.Fatalf("CompactBeforeGrowing left %d slots", len(m.entries))
	}
	if v, ok := m.Get(mk(63)); !ok || v.Num != 63 {
		t.Fatal("Get after compaction")
	}

	// Not full: no compaction.
	m2 := NewOrderedMap()
	for n := range 64 {
		k, v := key(uint64(n))
		m2.Set(k, v, v)
	}
	m2.entries = append(m2.entries[:64:64], MapEntry{})[:64]
	for n := 0; n < 60; n++ {
		m2.entries[n] = MapEntry{}
		delete(m2.index, mk(uint64(n)))
		m2.Live--
	}
	m2.CompactBeforeGrowing()
	if len(m2.entries) != 64 {
		t.Fatal("compacted with spare capacity")
	}
}

func TestSweepWeakAndCompactWithin(t *testing.T) {
	m := NewOrderedMap()
	for n := range uint32(100) {
		m.Set(MapKeyObjVal(n), value.ObjVal(n), value.NumVal(float64(n)))
	}
	m.Set(MapKeyNumVal(1), value.NumVal(1), value.Undef())

	// Sweep everything but multiples of 10; non-object keys survive.
	at := uint64(0)
	for m.SweepWeak(&at, 7, func(id value.Id) bool { return id%10 == 0 }) > 0 {
	}
	if m.Live != 11 || len(m.entries) != 101 {
		t.Fatalf("live=%d slots=%d", m.Live, len(m.entries))
	}
	if m.CompactWithin(50) != 0 || len(m.entries) != 101 {
		t.Fatal("CompactWithin exceeded its limit")
	}
	if n := m.CompactWithin(200); n != 101 || len(m.entries) != 11 {
		t.Fatalf("CompactWithin = %d, slots=%d", n, len(m.entries))
	}
	if m.CompactWithin(200) != 0 {
		t.Fatal("CompactWithin with no tombstones")
	}
	for n := uint32(0); n < 100; n += 10 {
		if v, ok := m.Get(MapKeyObjVal(n)); !ok || v.Num != float64(n) {
			t.Fatalf("Get(%d) after compaction", n)
		}
	}

	// Scan with a positioned cursor after compaction.
	var seen []value.Value
	at = 0
	for m.Scan(&at, 4, func(k, _ value.Value) { seen = append(seen, k) }) > 0 {
	}
	if len(seen) != 11 || at != 101 {
		t.Fatalf("Scan saw %d, at=%d", len(seen), at)
	}
}

// Stress tests

// key returns the map key and value for number n.
func key(n uint64) (MapKey, value.Value) {
	f := float64(n)
	return MapKeyNumBits(math.Float64bits(f)), value.NumVal(f)
}

// mk returns the map key for number n.
func mk(n uint64) MapKey {
	k, _ := key(n)
	return k
}

// keys returns the numeric keys of m in order.
func keys(m *OrderedMap) []float64 {
	var out []float64
	for k := range m.Iter() {
		out = append(out, k.Num)
	}
	return out
}

// lcg is a small deterministic generator.
func lcg(state *uint64) uint64 {
	*state = *state*6364136223846793005 + 1442695040888963407
	return *state >> 33
}

// assertBounded checks the storage stays within live + max(live, 32).
func assertBounded(t *testing.T, m *OrderedMap) {
	t.Helper()
	if len(m.entries) > m.Live+max(m.Live, 32) {
		t.Fatalf("%d slots for %d entries", len(m.entries), m.Live)
	}
}

func TestChurnAroundTwoThousandEntriesStaysWithinTwiceTheLiveOnes(t *testing.T) {
	// A Map deleting random keys and a Set deleting its oldest, around 2,000 entries.
	mp, set := NewOrderedMap(), NewOrderedMap()
	var live, order []uint64
	rng := uint64(7)
	const ops = 200_000
	for n := uint64(0); n < ops; n++ {
		k, v := key(n)
		mp.Set(k, v, v)
		set.Set(k, v, value.Undef())
		live = append(live, n)
		order = append(order, n)
		if len(live) > 2000 {
			i := int(lcg(&rng) % uint64(len(live)))
			gone := live[i]
			live[i] = live[len(live)-1]
			live = live[:len(live)-1]
			if !mp.Delete(mk(gone)) {
				t.Fatalf("map delete %d", gone)
			}
			if !set.Delete(mk(order[0])) {
				t.Fatalf("set delete %d", order[0])
			}
			order = order[1:]
		}
		assertBounded(t, mp)
		assertBounded(t, set)
	}
	slices.Sort(live)
	got := keys(mp)
	slices.Sort(got)
	if !slices.Equal(got, toFloats(live)) {
		t.Fatal("map keys differ")
	}
	if !slices.Equal(keys(set), toFloats(order)) {
		t.Fatal("set keys differ")
	}
	if v, ok := mp.Get(mk(ops - 1)); !ok || v.Num != ops-1 {
		t.Fatal("last key missing")
	}
}

// toFloats converts integers to float64s.
func toFloats(ns []uint64) []float64 {
	out := make([]float64, len(ns))
	for i, n := range ns {
		out[i] = float64(n)
	}
	return out
}

func TestPermanentFirstKeyWithChurnBehindItStaysBounded(t *testing.T) {
	m := NewOrderedMap()
	first := uint64(math.MaxUint64 >> 12)
	k, v := key(first)
	m.Set(k, v, v)
	const ops = 400_000
	for n := uint64(0); n < ops; n++ {
		k, v := key(n)
		m.Set(k, v, v)
		if n >= 2000 && !m.Delete(mk(n-2000)) {
			t.Fatalf("delete %d", n-2000)
		}
		assertBounded(t, m)
	}
	if m.sparse == nil {
		t.Fatal("expected sparse positions")
	}
	got := keys(m)
	if got[0] != float64(first) {
		t.Fatalf("first key = %v", got[0])
	}
	var want []float64
	for n := uint64(ops - 2000); n < ops; n++ {
		want = append(want, float64(n))
	}
	if !slices.Equal(got[1:], want) {
		t.Fatal("tail keys differ")
	}
	at := uint64(0)
	if k, _, ok := m.NextEntry(&at); !ok || k.Num != v.Num {
		t.Fatal("NextEntry from 0")
	}
	if v, ok := m.Get(mk(ops - 1)); !ok || v.Num != ops-1 {
		t.Fatal("last key missing")
	}
}

func TestWeakScanAndSweepResumeThroughCompaction(t *testing.T) {
	obj := func(n uint32) (MapKey, value.Value) { return MapKeyObjVal(n), value.ObjVal(n) }

	// churn makes a few deletes and inserts, as a program does between steps.
	churn := func(m *OrderedMap, present *[]uint32, next *uint32, rng *uint64) {
		for range lcg(rng) % 8 {
			if lcg(rng)%4 != 0 && len(*present) > 0 {
				// The sweep may have deleted it first.
				p := *present
				i := int(lcg(rng) % uint64(len(p)))
				gone := p[i]
				p[i] = p[len(p)-1]
				*present = p[:len(p)-1]
				m.Delete(MapKeyObjVal(gone))
			} else {
				k, v := obj(*next)
				m.Set(k, v, v)
				*present = append(*present, *next)
				*next++
			}
		}
	}

	rng := uint64(5)
	for range 50 {
		m := NewOrderedMap()
		present := make([]uint32, 500)
		for i := range present {
			present[i] = uint32(i)
			k, v := obj(uint32(i))
			m.Set(k, v, v)
		}
		next := uint32(500)
		start := slices.Clone(present)

		// Scan a few slots at a time while the map churns.
		var seen []uint32
		at := uint64(0)
		compactions := 0
		for m.Scan(&at, 3, func(k, _ value.Value) { seen = append(seen, k.Obj) }) > 0 {
			slots := len(m.entries)
			churn(m, &present, &next, &rng)
			if len(m.entries) < slots {
				compactions++
			}
		}
		if compactions == 0 {
			t.Fatal("no compaction happened")
		}
		counts := map[uint32]int{}
		for _, n := range seen {
			counts[n]++
		}
		for n, c := range counts {
			if c != 1 {
				t.Fatalf("%d scanned %d times", n, c)
			}
		}
		for _, n := range start {
			if slices.Contains(present, n) && counts[n] != 1 {
				t.Fatalf("%d stayed but was not scanned", n)
			}
		}

		// Sweep; keys made during the sweep are black, as the program's are.
		born := next
		isLive := func(n uint32) bool { return n%2 == 0 || n >= born }
		at = 0
		for m.SweepWeak(&at, 3, isLive) > 0 {
			churn(m, &present, &next, &rng)
		}
		var left []uint32
		for k := range m.Iter() {
			left = append(left, k.Obj)
		}
		slices.Sort(left)
		var want []uint32
		for _, n := range present {
			if isLive(n) {
				want = append(want, n)
			}
		}
		slices.Sort(want)
		if !slices.Equal(left, want) {
			t.Fatalf("left %d keys, want %d", len(left), len(want))
		}
		if m.Live != len(left) {
			t.Fatalf("Live = %d, want %d", m.Live, len(left))
		}
		for _, n := range left {
			if v, ok := m.Get(MapKeyObjVal(n)); !ok || v.Obj != n {
				t.Fatalf("Get(%d)", n)
			}
		}
	}
}

func TestCursorsFollowLogicalPositionsThroughCompactionAndClear(t *testing.T) {
	// A model list that only ever gains tombstones, against the real map.
	m := NewOrderedMap()
	var model []*uint64
	slot := map[uint64]int{}
	var live []uint64
	type cursor struct {
		at uint64
		i  int
	}
	var cursors [4]cursor
	rng := uint64(11)
	next := uint64(0)
	for round := range 200_000 {
		r := lcg(&rng) % 100
		switch {
		case r < 45:
			k, v := key(next)
			m.Set(k, v, v)
			slot[next] = len(model)
			n := next
			model = append(model, &n)
			live = append(live, next)
			next++
		case r < 90 && len(live) > 0:
			i := int(lcg(&rng) % uint64(len(live)))
			gone := live[i]
			live[i] = live[len(live)-1]
			live = live[:len(live)-1]
			if !m.Delete(mk(gone)) {
				t.Fatalf("delete %d", gone)
			}
			model[slot[gone]] = nil
			delete(slot, gone)
		case r == 90 && round%7 == 0:
			m.Clear()
			for i := range model {
				model[i] = nil
			}
			clear(slot)
			live = live[:0]
		default:
			c := &cursors[lcg(&rng)%4]
			for c.i < len(model) && model[c.i] == nil {
				c.i++
			}
			var want *uint64
			if c.i < len(model) {
				want = model[c.i]
				c.i++
			}
			k, _, ok := m.NextEntry(&c.at)
			if ok != (want != nil) || (ok && k.Num != float64(*want)) {
				t.Fatalf("round %d: cursor got %v/%v, want %v", round, k, ok, want)
			}
		}
		assertBounded(t, m)
	}
}

// Edge cases

func TestPropsReserveExactKeepsSufficientCapacity(t *testing.T) {
	var p Props
	p.ReserveExact(4)
	if got := cap(p.Items.props); got != 4 {
		t.Fatalf("cap after ReserveExact(4) = %d, want 4", got)
	}
	p.PushNew(1, value.NumVal(1), FlagDefault)
	backing := &p.Items.props[:1][0]

	// Enough room already: neither reallocates nor shrinks.
	for _, n := range []int{0, 1, 3} {
		p.ReserveExact(n)
		if got := cap(p.Items.props); got != 4 {
			t.Fatalf("cap after ReserveExact(%d) = %d, want 4", n, got)
		}
		if &p.Items.props[:1][0] != backing {
			t.Fatalf("ReserveExact(%d) reallocated", n)
		}
	}
	if v, ok := p.Get(1); !ok || v != value.NumVal(1) {
		t.Fatalf("Get(1) = %v, %v", v, ok)
	}

	// Not enough room: grows to exactly len+n.
	p.ReserveExact(5)
	if got := cap(p.Items.props); got != 6 {
		t.Fatalf("cap after ReserveExact(5) = %d, want 6", got)
	}
}

func TestPropsPropMissing(t *testing.T) {
	var p Props
	if got, ok := p.Prop(1); ok || got != (Prop{}) {
		t.Fatalf("Prop on empty = %+v, %v", got, ok)
	}
	p.PushNew(1, value.NumVal(1), FlagDefault)
	if got, ok := p.Prop(2); ok || got != (Prop{}) {
		t.Fatalf("Prop(missing) = %+v, %v", got, ok)
	}
	if got, ok := p.Prop(1); !ok || got.Key != 1 || got.Value() != value.NumVal(1) {
		t.Fatalf("Prop(1) = %+v, %v", got, ok)
	}
}

// clonerData is a payload that copies itself.
type clonerData struct {
	vals []int
}

func (c *clonerData) Clone() any { return &clonerData{vals: slices.Clone(c.vals)} }

func TestPayloadClone(t *testing.T) {
	var nilPayload *Payload
	if nilPayload.Clone() != nil {
		t.Fatal("nil Payload clone should be nil")
	}

	orig := &clonerData{vals: []int{1, 2}}
	p := &Payload{Data: orig}
	c := p.Clone()
	if c == p {
		t.Fatal("Clone returned the receiver")
	}
	got, ok := c.Data.(*clonerData)
	if !ok || got == orig || !slices.Equal(got.vals, orig.vals) {
		t.Fatalf("Cloner payload clone = %#v", c.Data)
	}
	got.vals[0] = 99
	if orig.vals[0] != 1 {
		t.Fatal("Cloner payload clone shares its data")
	}

	// Other data is shared.
	shared := []int{1}
	s := (&Payload{Data: shared}).Clone()
	if sd := s.Data.([]int); &sd[0] != &shared[0] {
		t.Fatal("non-Cloner payload should be shared")
	}
}

func TestCloneBaseErrorWithFailurePanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("CloneBase of an error with a failure should panic")
		}
	}()
	o := NewObj(nil, &KindError{Failure: &Failure{Kind: "TypeError", Message: "m"}})
	o.CloneBase()
}

func TestCloneBootNilData(t *testing.T) {
	tests := []struct {
		kind  Kind
		check func(Kind) bool
	}{
		{&KindPromise{}, func(k Kind) bool { p, ok := k.(*KindPromise); return ok && p.Data == nil }},
		{&KindUrl{}, func(k Kind) bool { u, ok := k.(*KindUrl); return ok && u.Data == nil }},
		{&KindSearchParams{}, func(k Kind) bool { s, ok := k.(*KindSearchParams); return ok && s.Data == nil }},
		{&KindHeaders{}, func(k Kind) bool { h, ok := k.(*KindHeaders); return ok && h.Data == nil }},
	}
	for _, tc := range tests {
		o := NewObj(nil, tc.kind)
		c, err := o.CloneBoot()
		if err != nil {
			t.Fatalf("CloneBoot(%T): %v", tc.kind, err)
		}
		if !tc.check(c.Kind) {
			t.Errorf("CloneBoot(%T) kind = %#v", tc.kind, c.Kind)
		}
	}

	o := NewObj(nil, nil)
	c, err := o.CloneBoot()
	if err == nil {
		t.Fatal("CloneBoot of a nil kind should fail")
	}
	if c.Kind != nil || c.Proto != nil {
		t.Fatalf("CloneBoot of a nil kind = %+v", c)
	}
}

// positionsOf returns the logical positions of m's live entries.
func positionsOf(m *OrderedMap) []uint64 {
	var out []uint64
	for e := range m.Positioned() {
		out = append(out, e.Pos)
	}
	return out
}

func TestOrderedMapCloneSparse(t *testing.T) {
	m := NewOrderedMap()
	for i := range uint64(100) {
		k, v := key(i)
		m.Set(k, v, v)
	}
	// Deleting from the middle compacts into sparse positions.
	for i := uint64(10); i <= 60; i++ {
		m.Delete(mk(i))
	}
	if m.sparse == nil || len(m.entries) != m.Live || m.Live != 49 {
		t.Fatalf("setup: sparse=%v slots=%d live=%d", m.sparse != nil, len(m.entries), m.Live)
	}
	wantPos := positionsOf(m)
	wantKeys := keys(m)

	c := m.Clone()
	if c.sparse == nil || c.sparse == m.sparse || &c.sparse.positions[0] == &m.sparse.positions[0] {
		t.Fatal("clone shares sparse positions")
	}
	if !slices.Equal(positionsOf(c), wantPos) || !slices.Equal(keys(c), wantKeys) || c.End() != m.End() {
		t.Fatal("clone differs from the original")
	}
	for i := range uint64(100) {
		if c.Has(mk(i)) != m.Has(mk(i)) {
			t.Fatalf("Has(%d) differs", i)
		}
	}

	// Mutating the clone leaves the original alone, and vice versa.
	c.Delete(mk(0))
	k, v := key(200)
	c.Set(k, v, v)
	if got := positionsOf(c); got[len(got)-1] != 100 {
		t.Fatalf("clone insert position = %d, want 100", got[len(got)-1])
	}
	if !m.Has(mk(0)) || m.Has(mk(200)) || m.Live != 49 || m.End() != 100 {
		t.Fatal("clone mutation reached the original")
	}
	if !slices.Equal(positionsOf(m), wantPos) || !slices.Equal(keys(m), wantKeys) {
		t.Fatal("original positions changed")
	}
	k, v = key(300)
	m.Set(k, v, v)
	if c.Has(mk(300)) || !c.Has(mk(200)) || c.Has(mk(0)) {
		t.Fatal("original mutation reached the clone")
	}
}

func TestOrderedMapScanAndSweepNonPositiveLimit(t *testing.T) {
	dense := NewOrderedMap()
	for i := range uint32(4) {
		dense.Set(MapKeyObjVal(i), value.ObjVal(i), value.ObjVal(i))
	}
	sparseMap := dense.Clone()
	sparseMap.sparse = &sparse{positions: []uint64{0, 2, 5, 9}, next: 10}

	for name, m := range map[string]*OrderedMap{"empty": NewOrderedMap(), "dense": dense, "sparse": sparseMap} {
		for _, limit := range []int{0, -1, math.MinInt} {
			for _, start := range []uint64{0, 2, 100} {
				at := start
				called := false
				if n := m.Scan(&at, limit, func(_, _ value.Value) { called = true }); n != 0 || at != start || called {
					t.Errorf("%s Scan(at=%d, limit=%d) = %d, at %d, called %v", name, start, limit, n, at, called)
				}
				live := m.Live
				at = start
				if n := m.SweepWeak(&at, limit, func(value.Id) bool { return false }); n != 0 || at != start || m.Live != live {
					t.Errorf("%s SweepWeak(at=%d, limit=%d) = %d, at %d, live %d", name, start, limit, n, at, m.Live)
				}
			}
		}
	}
}
