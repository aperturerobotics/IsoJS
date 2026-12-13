package reach

import (
	"math"
	"testing"
)

func collect(fn func(visit func(Ref))) []Ref {
	var out []Ref
	fn(func(r Ref) { out = append(out, r) })
	return out
}

func hasRef(refs []Ref, want Ref) bool {
	for _, r := range refs {
		if r == want {
			return true
		}
	}
	return false
}

func TestRootsAndMeasuringFlag(t *testing.T) {
	// Build a VM exercising stacks, frames, globals, constants, templates, jobs,
	// coroutines, conversion requests, read caches, and host bridge state.
	tplObj := Id(50)
	coroProm := Id(60)
	promLike := Id(70)
	closeId := Id(80)
	cookedVal := StrValue(11)

	vm := &VM{
		Stack: []Slot{
			{Raw: 7, Value: ObjValue(1)},
			{Raw: math.MaxUint32 + 1, Value: BigValue(2, false)},
			{Raw: math.MaxUint32 + 2, Value: BigValue(3, true)},
		},
		Frames: []Frame{
			{
				Extra:     []Value{StrValue(10)},
				Upvals:    []uint32{9},
				Kind:      FrameGenerator,
				Generator: 20,
				Resume:    ResumeCollect,
				Collect:   21,
			},
		},
		Globals:         []Value{ObjValue(4)},
		Session:         &SessionState{Exports: []Value{ObjValue(5)}},
		Live:            []Value{ObjValue(6)},
		Lends:           []Id{7},
		GlobalMap:       []GlobalEntry{{Key: 100, Value: ObjValue(8)}},
		GlobalNames:     []Atom{101},
		ResolvedGlobals: []Atom{102},
		Protos: []Proto{
			{HasPositions: true, Source: 0, Atoms: []Atom{200}},
			{HasPositions: false, Source: 0, Atoms: []Atom{201}},
			{HasPositions: true, Source: 1, Atoms: []Atom{202}},
		},
		Consts:       []Value{StrValue(12)},
		Templates:    []TemplateSite{{Cooked: []*Value{&cookedVal, nil}, Raw: []Value{StrValue(13)}}},
		Std:          StdProtos{RegExp: 30, Crypto: 31, Typed: []Id{32}},
		TemplateObjs: []*Id{&tplObj, nil},
		Jobs: []Job{
			{
				Kind: JobReaction,
				Reaction: Reaction{
					Kind:   ReactionFromSync,
					Target: 40,
					Close:  &closeId,
				},
				Outcome: Outcome{Ok: true, Value: ObjValue(41)},
			},
			{
				Kind:     JobThenable,
				Promise:  42,
				Thenable: ObjValue(43),
				Then:     ObjValue(44),
			},
		},
		Inbox: []Id{45},
		Coroutines: []Coroutine{
			{
				Saved: &SavedFrame{
					Frame: &Frame{Upvals: []uint32{14}},
					Above: []Frame{{Extra: []Value{ObjValue(46)}}},
					Stack: []Slot{{Raw: 15, Value: ObjValue(47)}},
				},
				Promise: &coroProm,
			},
		},
		Replay:     []Value{ObjValue(48)},
		ConvertReq: &ConvertRequest{Kind: ConvertList, Values: []Value{ObjValue(49)}},
		Reads: ReadCache{
			Table:   []ReadEntry{{Receiver: ObjValue(51), Value: ObjValue(52)}},
			Missing: []Value{ObjValue(53)},
		},
		OpenedNext: &OpenedNext{Iter: 54, Next: ObjValue(55)},
		Host: HostState{
			Queued:         []HostQueued{{Kind: QueuedCall, Primary: 61, Promise: 62}},
			TaskTags:       []Id{63},
			CallPromises:   []Id{64},
			RestartIds:     []Id{65},
			Suggestions:    []Id{66},
			PromiseLike:    &promLike,
			Unhandled:      []UnhandledRejection{{Promise: 67, Reason: StrValue(16)}},
			ModulesLoaded:  []Value{ObjValue(68)},
			Namespaces:     []Value{ObjValue(69)},
			HostNamespaces: []Atom{103},
		},
		Outcome: &Outcome{Ok: false, Value: ObjValue(71)},
	}

	// Verify normal Roots includes constants, dynamic proto atoms, and heap BigInts,
	// while excluding inline BigInts and regular positioned source-0 proto atoms.
	full := collect(func(v func(Ref)) { Roots(vm, v) })
	mustHave := []Ref{
		CellRef(7), ObjRef(1), ObjRef(3),
		StrRef(10), CellRef(9), ObjRef(20), ObjRef(21),
		ObjRef(4), ObjRef(5), ObjRef(6), ObjRef(7),
		AtomRef(100), ObjRef(8), AtomRef(101), AtomRef(102),
		AtomRef(201), AtomRef(202), StrRef(12), StrRef(11), StrRef(13),
		ObjRef(30), ObjRef(31), ObjRef(32), ObjRef(50),
		ObjRef(40), ObjRef(80), ObjRef(41), ObjRef(42), ObjRef(43), ObjRef(44),
		ObjRef(45), CellRef(14), ObjRef(46), CellRef(15), ObjRef(47), ObjRef(60),
		ObjRef(48), ObjRef(49), ObjRef(51), ObjRef(52), ObjRef(53), ObjRef(54), ObjRef(55),
		ObjRef(61), ObjRef(62), ObjRef(63), ObjRef(64), ObjRef(65), ObjRef(66),
		ObjRef(70), ObjRef(67), StrRef(16), ObjRef(68), ObjRef(69), AtomRef(103),
		ObjRef(71),
	}
	for _, want := range mustHave {
		if !hasRef(full, want) {
			t.Errorf("Roots missing expected ref %+v", want)
		}
	}
	if hasRef(full, ObjRef(2)) {
		t.Errorf("Roots unexpectedly visited inline BigInt")
	}
	if hasRef(full, AtomRef(200)) {
		t.Errorf("Roots unexpectedly visited non-dynamic proto atom")
	}

	// Verify measuring=true omits program constants, templates, and dynamic proto atoms.
	measured := collect(func(v func(Ref)) { RootsBut(vm, true, v) })
	for _, omitted := range []Ref{AtomRef(201), AtomRef(202), StrRef(12), StrRef(11), StrRef(13)} {
		if hasRef(measured, omitted) {
			t.Errorf("RootsBut(measuring=true) should omit %+v", omitted)
		}
	}
}

func TestBulkSlicingAndEphemerons(t *testing.T) {
	// Verify BulkOf paginates across own properties and array elements cleanly.
	arr := &Obj{
		Props: []Prop{
			{Key: 1, Value: ObjValue(10)},
			{Key: 2, Value: ObjValue(11)},
		},
		Kind:  KindArray,
		Items: []Value{ObjValue(20), ObjValue(21), ObjValue(22)},
	}
	if got := BulkLenOf(arr, true); got != 5 {
		t.Fatalf("BulkLenOf(arr) = %d, want 5", got)
	}
	sliceRefs := collect(func(v func(Ref)) { Bulk(arr, 1, 4, v) })
	wantSlice := []Ref{AtomRef(2), ObjRef(11), ObjRef(20), ObjRef(21)}
	if len(sliceRefs) != len(wantSlice) {
		t.Fatalf("Bulk(1, 4) len = %d, want %d (%v)", len(sliceRefs), len(wantSlice), sliceRefs)
	}
	for i := range wantSlice {
		if sliceRefs[i] != wantSlice[i] {
			t.Errorf("Bulk(1, 4)[%d] = %+v, want %+v", i, sliceRefs[i], wantSlice[i])
		}
	}

	// Verify WeakMap entries are omitted when ephemerons=true and traced when ephemerons=false.
	wm := &Obj{
		Props: []Prop{{Key: 5, Value: ObjValue(50)}},
		Kind:  KindWeakMap,
		MapSlots: []MapSlot{
			{Occupied: false, Key: ObjValue(99), Value: ObjValue(99)},
			{Occupied: true, Key: ObjValue(60), Value: ObjValue(61)},
		},
	}
	if got := BulkLenOf(wm, true); got != 1 {
		t.Fatalf("BulkLenOf(wm, true) = %d, want 1", got)
	}
	if got := BulkLenOf(wm, false); got != 3 {
		t.Fatalf("BulkLenOf(wm, false) = %d, want 3", got)
	}
	ephRefs := collect(func(v func(Ref)) { Bulk(wm, 0, 10, v) })
	if hasRef(ephRefs, ObjRef(60)) || hasRef(ephRefs, ObjRef(61)) {
		t.Errorf("Bulk should omit WeakMap ephemeron entries: %v", ephRefs)
	}
	allRefs := collect(func(v func(Ref)) { BulkOf(wm, false, 0, 10, v) })
	if !hasRef(allRefs, ObjRef(60)) || !hasRef(allRefs, ObjRef(61)) {
		t.Errorf("BulkOf(false) should include WeakMap entries: %v", allRefs)
	}
	if hasRef(allRefs, ObjRef(99)) {
		t.Errorf("BulkOf(false) should skip unoccupied map slots")
	}
}

func TestHeadAndChildrenAcrossKinds(t *testing.T) {
	// Exercise specialized object kinds to verify Head and Children cover all edges.
	proto := Id(1)
	searchURL := Id(99)
	cases := []struct {
		name string
		obj  Obj
		want []Ref
	}{
		{
			name: "closure",
			obj: Obj{
				Proto: &proto,
				Kind:  KindClosure,
				Closure: ClosureData{
					This:   ObjValue(2),
					Home:   ObjValue(3),
					Fields: ObjValue(4),
					Upvals: []uint32{5, 6},
				},
			},
			want: []Ref{ObjRef(1), ObjRef(2), ObjRef(3), ObjRef(4), CellRef(5), CellRef(6)},
		},
		{
			name: "promise",
			obj: Obj{
				Kind: KindPromise,
				Promise: PromiseData{
					State:  PromiseFulfilled,
					Result: ObjValue(10),
					Reactions: []Reaction{
						{Kind: ReactionThen, OnFul: ObjValue(11), OnRej: ObjValue(12), Derived: 13},
						{Kind: ReactionFinally, Cleanup: ObjValue(14), Derived: 15},
						{Kind: ReactionRestore, Derived: 16, Outcome: Outcome{Ok: true, Value: ObjValue(17)}},
					},
				},
			},
			want: []Ref{ObjRef(10), ObjRef(11), ObjRef(12), ObjRef(13), ObjRef(14), ObjRef(15), ObjRef(16), ObjRef(17)},
		},
		{
			name: "iter_helper_flatmap",
			obj: Obj{
				Kind: KindIterHelper,
				IterHelper: IterHelperData{
					Iter:     ObjValue(20),
					Next:     ObjValue(21),
					Site:     ObjValue(22),
					Op:       HelperFlatMap,
					Fn:       ObjValue(23),
					HasInner: true,
					InnerA:   ObjValue(24),
					InnerB:   ObjValue(25),
				},
			},
			want: []Ref{ObjRef(20), ObjRef(21), ObjRef(22), ObjRef(23), ObjRef(24), ObjRef(25)},
		},
		{
			name: "async_generator",
			obj: Obj{
				Kind: KindAsyncGenerator,
				AsyncGen: AsyncGenData{
					State: GenState{Kind: GenSuspended, Saved: &SavedFrame{Stack: []Slot{{Raw: 30, Value: ObjValue(31)}}}},
					Queue: []AsyncGenRequest{{Value: ObjValue(32), Promise: 33}},
				},
			},
			want: []Ref{CellRef(30), ObjRef(31), ObjRef(32), ObjRef(33)},
		},
		{
			name: "search_params_and_namespace",
			obj: Obj{
				Kind:      KindSearchParams,
				SearchURL: &searchURL,
				Props:     []Prop{{Key: 7, Value: StrValue(8)}},
			},
			want: []Ref{ObjRef(99), AtomRef(7), StrRef(8)},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := collect(func(v func(Ref)) { Children(&tc.obj, v) })
			for _, w := range tc.want {
				if !hasRef(got, w) {
					t.Errorf("Children(%s) missing %+v in %v", tc.name, w, got)
				}
			}
		})
	}
}

func TestNilInputs(t *testing.T) {
	// Every entry point tolerates nil inputs without visiting anything.
	visited := 0
	visit := func(Ref) { visited++ }
	RootsBut(nil, false, visit)
	Roots(nil, visit)
	Children(nil, visit)
	Head(nil, visit)
	BulkOf(nil, false, 0, 10, visit)
	Bulk(nil, 0, 10, visit)
	if visited != 0 {
		t.Fatalf("nil inputs visited %d refs, want 0", visited)
	}
	if got := BulkLenOf(nil, true); got != 0 {
		t.Fatalf("BulkLenOf(nil) = %d, want 0", got)
	}
}

func TestRootsConvertKindsAndEmptyVM(t *testing.T) {
	// An empty VM still visits the 17 fixed StdProtos ids (all zero).
	empty := collect(func(v func(Ref)) { Roots(&VM{}, v) })
	if len(empty) != 17 {
		t.Fatalf("Roots(empty VM) visited %d refs, want 17", len(empty))
	}

	// ConvertOne and ConvertRead requests trace their respective values.
	one := collect(func(v func(Ref)) {
		Roots(&VM{ConvertReq: &ConvertRequest{Kind: ConvertOne, One: ObjValue(90), Values: []Value{ObjValue(91)}}}, v)
	})
	if !hasRef(one, ObjRef(90)) || hasRef(one, ObjRef(91)) {
		t.Errorf("ConvertOne traced wrong values: %v", one)
	}
	read := collect(func(v func(Ref)) {
		Roots(&VM{ConvertReq: &ConvertRequest{Kind: ConvertRead, Reads: []Value{ObjValue(92)}, One: ObjValue(93)}}, v)
	})
	if !hasRef(read, ObjRef(92)) || hasRef(read, ObjRef(93)) {
		t.Errorf("ConvertRead traced wrong values: %v", read)
	}

	// Coroutines without saved frames or promises, and non-collect generator frames.
	vm := &VM{
		Coroutines: []Coroutine{{}},
		Frames:     []Frame{{Kind: FrameGenerator, Generator: 94, Resume: ResumeNormal, Collect: 95}},
		Jobs:       []Job{{Kind: JobReaction, Reaction: Reaction{Kind: ReactionAwait, Target: 96}}},
	}
	got := collect(func(v func(Ref)) { Roots(vm, v) })
	if !hasRef(got, ObjRef(94)) || hasRef(got, ObjRef(95)) || hasRef(got, ObjRef(96)) {
		t.Errorf("unexpected refs for generator frame/await job: %v", got)
	}
}

func TestBulkOfRanges(t *testing.T) {
	arr := &Obj{
		Props: []Prop{{Key: 1, Value: ObjValue(10)}},
		Kind:  KindArguments,
		Items: []Value{ObjValue(20), ObjValue(21)},
	}
	cases := []struct {
		name     string
		from, to int
		want     []Ref
	}{
		{"empty", 1, 1, nil},
		{"inverted", 3, 1, nil},
		{"negative_from", -5, 1, []Ref{AtomRef(1), ObjRef(10)}},
		{"negative_both", -5, -1, nil},
		{"props_only", 0, 1, []Ref{AtomRef(1), ObjRef(10)}},
		{"items_only", 1, 3, []Ref{ObjRef(20), ObjRef(21)}},
		{"partial_items", 2, 3, []Ref{ObjRef(21)}},
		{"out_of_bounds", 3, 100, nil},
		{"far_out_of_bounds", 50, 100, nil},
		{"all_clamped", -1, math.MaxInt, []Ref{AtomRef(1), ObjRef(10), ObjRef(20), ObjRef(21)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := collect(func(v func(Ref)) { BulkOf(arr, true, tc.from, tc.to, v) })
			if len(got) != len(tc.want) {
				t.Fatalf("BulkOf(%d, %d) = %v, want %v", tc.from, tc.to, got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("BulkOf(%d, %d)[%d] = %+v, want %+v", tc.from, tc.to, i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestBulkKinds(t *testing.T) {
	slots := []MapSlot{
		{Occupied: true, Key: ObjValue(1), Value: StrValue(2)},
		{Occupied: false, Key: ObjValue(98), Value: ObjValue(99)},
	}
	cases := []struct {
		kind    ObjKind
		lenEph  int
		lenAll  int
		wantEph []Ref
		wantAll []Ref
	}{
		{KindMap, 2, 2, []Ref{ObjRef(1), StrRef(2)}, []Ref{ObjRef(1), StrRef(2)}},
		{KindSet, 2, 2, []Ref{ObjRef(1), StrRef(2)}, []Ref{ObjRef(1), StrRef(2)}},
		{KindWeakMap, 0, 2, nil, []Ref{ObjRef(1), StrRef(2)}},
		{KindWeakSet, 0, 2, nil, []Ref{ObjRef(1), StrRef(2)}},
		{KindListIter, 1, 1, []Ref{ObjRef(5)}, []Ref{ObjRef(5)}},
		{KindOrdinary, 0, 0, nil, nil},
	}
	for _, tc := range cases {
		o := &Obj{Kind: tc.kind, MapSlots: slots, Items: []Value{ObjValue(5)}}
		if got := BulkLenOf(o, true); got != tc.lenEph {
			t.Errorf("kind %d BulkLenOf(true) = %d, want %d", tc.kind, got, tc.lenEph)
		}
		if got := BulkLenOf(o, false); got != tc.lenAll {
			t.Errorf("kind %d BulkLenOf(false) = %d, want %d", tc.kind, got, tc.lenAll)
		}
		eph := collect(func(v func(Ref)) { BulkOf(o, true, 0, 10, v) })
		all := collect(func(v func(Ref)) { BulkOf(o, false, 0, 10, v) })
		if len(eph) != len(tc.wantEph) || len(all) != len(tc.wantAll) {
			t.Errorf("kind %d BulkOf eph=%v all=%v, want eph=%v all=%v", tc.kind, eph, all, tc.wantEph, tc.wantAll)
			continue
		}
		for i := range eph {
			if eph[i] != tc.wantEph[i] {
				t.Errorf("kind %d eph[%d] = %+v, want %+v", tc.kind, i, eph[i], tc.wantEph[i])
			}
		}
		for i := range all {
			if all[i] != tc.wantAll[i] {
				t.Errorf("kind %d all[%d] = %+v, want %+v", tc.kind, i, all[i], tc.wantAll[i])
			}
		}
	}
}

func TestHeadAllKinds(t *testing.T) {
	proto := Id(1)
	closeId := Id(77)
	cases := []struct {
		name string
		obj  Obj
		want []Ref
	}{
		{"ordinary", Obj{Kind: KindOrdinary, Proto: &proto}, []Ref{ObjRef(1)}},
		{"ordinary_no_proto", Obj{Kind: KindOrdinary}, nil},
		{"error", Obj{Kind: KindError, Proto: &proto}, []Ref{ObjRef(1)}},
		{"regexp", Obj{Kind: KindRegExp, Proto: &proto}, []Ref{ObjRef(1)}},
		{"date", Obj{Kind: KindDate}, nil},
		{"text_decoder", Obj{Kind: KindTextDecoder}, nil},
		{"headers", Obj{Kind: KindHeaders}, nil},
		{"bigint", Obj{Kind: KindBigInt}, nil},
		{"storage", Obj{Kind: KindStorage}, nil},
		{"map_head_only", Obj{Kind: KindMap, MapSlots: []MapSlot{{Occupied: true, Key: ObjValue(9)}}}, nil},
		{"str_iter", Obj{Kind: KindStrIter, StrIterStr: 3}, []Ref{StrRef(3)}},
		{"bytes", Obj{Kind: KindBytes, BytesStore: 4}, []Ref{ObjRef(4)}},
		{"host_items", Obj{Kind: KindHostItems, HostItems: [3]Value{ObjValue(5), StrValue(6), BigValue(7, true)}},
			[]Ref{ObjRef(5), StrRef(6), ObjRef(7)}},
		{"namespace_root", Obj{Kind: KindNamespace, Namespace: NamespaceData{Name: 8, IsRoot: true, Parent: 9}},
			[]Ref{AtomRef(8)}},
		{"namespace_child", Obj{Kind: KindNamespace, Namespace: NamespaceData{Name: 8, Parent: 9}},
			[]Ref{AtomRef(8), ObjRef(9)}},
		{"native", Obj{Kind: KindNative, NativeName: 10, NativeData: ObjValue(11)}, []Ref{AtomRef(10), ObjRef(11)}},
		{"bound", Obj{Kind: KindBound, Bound: BoundData{Target: ObjValue(12), This: StrValue(13), Args: []Value{ObjValue(14), {}}}},
			[]Ref{ObjRef(12), StrRef(13), ObjRef(14)}},
		{"promise_pending", Obj{Kind: KindPromise, Promise: PromiseData{State: PromisePending, Result: ObjValue(15)}}, nil},
		{"promise_rejected", Obj{Kind: KindPromise, Promise: PromiseData{State: PromiseRejected, Result: ObjValue(15)}},
			[]Ref{ObjRef(15)}},
		{"generator_done", Obj{Kind: KindGenerator, Generator: GenState{Kind: GenDone, Saved: &SavedFrame{Stack: []Slot{{Raw: 1, Value: ObjValue(16)}}}}}, nil},
		{"generator_running", Obj{Kind: KindGenerator, Generator: GenState{Kind: GenRunning, Saved: &SavedFrame{Stack: []Slot{{Raw: 1, Value: ObjValue(16)}}}}},
			[]Ref{CellRef(1), ObjRef(16)}},
		{"generator_suspended_nil", Obj{Kind: KindGenerator, Generator: GenState{Kind: GenSuspended}}, nil},
		{"array_iter", Obj{Kind: KindArrayIter, IterTarget: 17}, []Ref{ObjRef(17)}},
		{"map_iter", Obj{Kind: KindMapIter, IterTarget: 18}, []Ref{ObjRef(18)}},
		{"exotic_iter", Obj{Kind: KindExoticIter, IterTarget: 19}, []Ref{ObjRef(19)}},
		{"resolvers", Obj{Kind: KindResolvers, ResolversProm: 20}, []Ref{ObjRef(20)}},
		{"cross", Obj{Kind: KindCross, CrossValues: []Value{ObjValue(21), StrValue(22)}}, []Ref{ObjRef(21), StrRef(22)}},
		{"combinator", Obj{Kind: KindCombinator, Combinator: CombinatorData{Promise: 23, Values: []Value{ObjValue(24)}}},
			[]Ref{ObjRef(23), ObjRef(24)}},
		{"helper_wrap", Obj{Kind: KindIterHelper, IterHelper: IterHelperData{Iter: ObjValue(25), Next: ObjValue(26), Site: ObjValue(27), Op: HelperWrap, Fn: ObjValue(28)}},
			[]Ref{ObjRef(25), ObjRef(26), ObjRef(27)}},
		{"helper_take", Obj{Kind: KindIterHelper, IterHelper: IterHelperData{Op: HelperTake, Fn: ObjValue(28)}}, nil},
		{"helper_drop", Obj{Kind: KindIterHelper, IterHelper: IterHelperData{Op: HelperDrop, Fn: ObjValue(28)}}, nil},
		{"helper_map", Obj{Kind: KindIterHelper, IterHelper: IterHelperData{Op: HelperMap, Fn: ObjValue(28)}}, []Ref{ObjRef(28)}},
		{"helper_filter", Obj{Kind: KindIterHelper, IterHelper: IterHelperData{Op: HelperFilter, Fn: ObjValue(28)}}, []Ref{ObjRef(28)}},
		{"helper_flatmap_no_inner", Obj{Kind: KindIterHelper, IterHelper: IterHelperData{Op: HelperFlatMap, Fn: ObjValue(28), InnerA: ObjValue(29)}},
			[]Ref{ObjRef(28)}},
		{"url", Obj{Kind: KindURL, URLParams: 30}, []Ref{ObjRef(30)}},
		{"search_params_detached", Obj{Kind: KindSearchParams}, nil},
		{"async_gen_done", Obj{Kind: KindAsyncGenerator, AsyncGen: AsyncGenData{State: GenState{Kind: GenDone}}}, nil},
		{"accessor", Obj{Kind: KindAccessor, AccessorGet: ObjValue(31), AccessorSet: ObjValue(32)}, []Ref{ObjRef(31), ObjRef(32)}},
		{"async_from_sync", Obj{Kind: KindAsyncFromSync, AsyncSyncId: 33, AsyncSyncNext: ObjValue(34)}, []Ref{ObjRef(33), ObjRef(34)}},
		{"reactions_all", Obj{Kind: KindPromise, Promise: PromiseData{Reactions: []Reaction{
			{Kind: ReactionAwait, Target: 90},
			{Kind: ReactionProgram, Target: 91},
			{Kind: ReactionCross, Target: 40},
			{Kind: ReactionResolve, Target: 41},
			{Kind: ReactionComb, Target: 42},
			{Kind: ReactionAwaitGen, Target: 43},
			{Kind: ReactionGenReturn, Target: 44},
			{Kind: ReactionFromSync, Target: 45},
			{Kind: ReactionFromSync, Target: 46, Close: &closeId},
		}}}, []Ref{ObjRef(40), ObjRef(41), ObjRef(42), ObjRef(43), ObjRef(44), ObjRef(45), ObjRef(46), ObjRef(77)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := collect(func(v func(Ref)) { Head(&tc.obj, v) })
			if len(got) != len(tc.want) {
				t.Fatalf("Head(%s) = %v, want %v", tc.name, got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("Head(%s)[%d] = %+v, want %+v", tc.name, i, got[i], tc.want[i])
				}
			}
		})
	}
}
