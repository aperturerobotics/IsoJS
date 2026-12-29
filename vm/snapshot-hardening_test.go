package vm

import (
	"bytes"
	"encoding/binary"
	"encoding/gob"
	"errors"
	"math"
	"math/big"
	"math/rand/v2"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestRestoreSnapshotRejectsCorruptPayloads checks that out-of-range indices,
// oversized ICLen, 32-bit Src overflow values, bad WeakMap/WeakSet keys, and
// invalid payloads fail closed with ErrSnapshotCorrupt, never panic, and leave
// the target VM unchanged.
func TestRestoreSnapshotRejectsCorruptPayloads(t *testing.T) {
	// Build a rich valid snapshot containing a prototype, closure, cell,
	// generator, promise with reaction, WeakMap, WeakSet, BytesView, BigInt,
	// Proxy, MapIter, ExoticIter, AsyncFromSync, Decoder, and Namespace.
	v := New(RunHost{}, Limits{}, NewStrings())
	src := "function f() { return 1 }"
	fp := &FuncProto{
		Name:    v.Atoms.Intern("f"),
		Code:    []Op{{Code: OpUndef}, {Code: OpReturn}},
		ICSlots: make([]ICSlot, 1),
		Src:     &src,
	}
	v.Protos = append(v.Protos, fp)
	cellIdx := v.newCell()
	v.Cells[cellIdx] = NumValue(42)

	// Allocate heap objects for each payload kind under test.
	plain := v.Alloc(NewObj(NoID, ObjPlain))
	closObj := NewObj(NoID, ObjClosure)
	closObj.SetClosure(&ClosureData{Proto: fp, Upvals: []uint32{cellIdx}, Home: plain, This: UndefValue(), Fields: UndefValue()})
	closID := v.Alloc(closObj)

	wmObj := NewObj(NoID, ObjWeakMap)
	wmTbl := NewOrderedMap()
	wmTbl.Set(v.MapKey(ObjValue(plain)), ObjValue(plain), NumValue(7))
	wmObj.SetTable(wmTbl)
	wmID := v.Alloc(wmObj)

	wsObj := NewObj(NoID, ObjWeakSet)
	wsTbl := NewOrderedMap()
	wsTbl.Set(v.MapKey(ObjValue(plain)), ObjValue(plain), UndefValue())
	wsObj.SetTable(wsTbl)
	wsID := v.Alloc(wsObj)

	promID := v.NewPromise()
	derivedID := v.NewPromise()
	v.AddReaction(promID, Reaction{Kind: ReactionThen, OnFul: ObjValue(closID), Derived: derivedID})

	genObj := NewObj(NoID, ObjGenerator)
	genFrame := &Frame{Func: fp, PC: 1, Base: 0, Upvals: []uint32{cellIdx}, YieldPC: 0, Kind: FrameKind{Tag: FrameKindGenerator, GenID: NoID, Resume: Resume{CollectID: NoID}}}
	genObj.SetGen(&GenState{
		Status: GenSuspended,
		Saved: &SavedFrame{
			Frame:    genFrame,
			Parked:   true,
			Stack:    []Slot{cellValue(cellIdx), NumValue(1)},
			Handlers: []Handler{{PC: 1, SP: 1}},
			Started:  true,
		},
	})
	genID := v.Alloc(genObj)

	storeID := v.NewStorage([]byte{1, 2, 3, 4, 5, 6, 7, 8})
	bytesVal := v.NewBytesView(storeID, 0, 8, false)
	bytesID := bytesVal.Obj()
	bigObj := NewObj(NoID, ObjBigInt)
	bigObj.SetBigInt(bigIntFromString(t, "123456789012345678901234567890"))
	bigID := v.Alloc(bigObj)
	bigVal := BigValue(bigID)
	proxyID := v.NewProxy(plain, plain).Obj()

	mapObj := NewObj(NoID, ObjMap)
	mapObj.SetTable(NewOrderedMap())
	mapID := v.Alloc(mapObj)
	mapIterObj := NewObj(NoID, ObjMapIter)
	mapIterObj.SetMapIter(&MapIterData{Target: mapID, Pos: 0, Kind: IterEntries})
	mapIterID := v.Alloc(mapIterObj)

	exIterObj := NewObj(NoID, ObjExoticIter)
	exIterObj.SetExotic(&ExoticIterData{Target: plain, Pos: 0, Kind: IterValues})
	exIterID := v.Alloc(exIterObj)

	afsObj := NewObj(NoID, ObjAsyncFromSync)
	afsObj.SetData(&asyncFromSync{sync: plain, next: UndefValue()})
	afsID := v.Alloc(afsObj)

	decObj := NewObj(NoID, ObjDecoder)
	decObj.SetDecoder(&DecoderData{Encoding: "utf-8"})
	decID := v.Alloc(decObj)

	nsObj := NewObj(NoID, ObjNamespace)
	nsObj.SetNs(&NsPath{Name: v.Atoms.Intern("ns"), Parent: NoID, Root: true})
	nsID := v.Alloc(nsObj)

	// Keep every test object reachable so SaveSnapshot encodes them all.
	for _, val := range []Value{
		ObjValue(plain), ObjValue(closID), ObjValue(wmID), ObjValue(wsID),
		ObjValue(promID), ObjValue(derivedID), ObjValue(genID), ObjValue(bytesID),
		bigVal, ObjValue(proxyID), ObjValue(mapID), ObjValue(mapIterID),
		ObjValue(exIterID), ObjValue(afsID), ObjValue(decID), ObjValue(nsID),
		bindingValue(cellIdx, BindingLet),
	} {
		v.GlobalNames = append(v.GlobalNames, v.Names.Value)
		v.Globals = append(v.Globals, val)
	}
	blob, err := v.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}

	// Verify the baseline snapshot restores cleanly.
	if err := New(RunHost{}, Limits{}, NewStrings()).RestoreSnapshot(blob, nil); err != nil {
		t.Fatalf("baseline restore failed: %v", err)
	}

	// Exercise each corrupt mutation and verify ErrSnapshotCorrupt with no panic.
	pastObj := Id(v.Heap.Len())
	cases := map[string]func(*vmSnapshot){
		"huge ICLen":                      func(s *vmSnapshot) { s.Protos[0].ICLen = 1 << 30 },
		"ICLen past code":                 func(s *vmSnapshot) { s.Protos[0].ICLen = uint32(len(s.Protos[0].Code)) + 1 },
		"Src 0xFFFFFFFF":                  func(s *vmSnapshot) { s.Protos[0].Src = math.MaxUint32 },
		"Src past sources":                func(s *vmSnapshot) { s.Protos[0].Src = uint32(len(s.Sources)) + 1 },
		"closure upval past cells":        func(s *vmSnapshot) { s.Objs[closID].Closure.Upvals[0] = uint32(len(s.Cells)) },
		"closure upval max uint32":        func(s *vmSnapshot) { s.Objs[closID].Closure.Upvals[0] = math.MaxUint32 },
		"closure proto negative":          func(s *vmSnapshot) { s.Objs[closID].Closure.ProtoIdx = -1 },
		"closure proto past protos":       func(s *vmSnapshot) { s.Objs[closID].Closure.ProtoIdx = len(s.Protos) },
		"closure home past heap":          func(s *vmSnapshot) { s.Objs[closID].Closure.Home = pastObj },
		"closure missing payload":         func(s *vmSnapshot) { s.Objs[closID].Closure = nil },
		"global binding cell past cells":  func(s *vmSnapshot) { s.Globals[len(s.Globals)-1].Cell = uint32(len(s.Cells)) },
		"generator stack cell past cells": func(s *vmSnapshot) { s.Objs[genID].Gen.Saved.Stack[0].Cell = math.MaxUint32 },
		"generator frame proto past":      func(s *vmSnapshot) { s.Objs[genID].Gen.Saved.Frame.ProtoIdx = len(s.Protos) },
		"generator frame PC past code":    func(s *vmSnapshot) { s.Objs[genID].Gen.Saved.Frame.PC = len(s.Protos[0].Code) + 1 },
		"generator frame YieldPC past":    func(s *vmSnapshot) { s.Objs[genID].Gen.Saved.Frame.YieldPC = uint32(len(s.Protos[0].Code)) },
		"generator handler PC past code":  func(s *vmSnapshot) { s.Objs[genID].Gen.Saved.Handlers[0].PC = uint32(len(s.Protos[0].Code)) + 1 },
		"generator handler SP past stack": func(s *vmSnapshot) { s.Objs[genID].Gen.Saved.Handlers[0].SP = 999 },
		"generator base frame HBase nonzero": func(s *vmSnapshot) {
			s.Objs[genID].Gen.Saved.Frame.HBase = 1
			s.Objs[genID].Gen.Saved.Handlers[0].PC = 999
		},
		"GlobalNames length mismatch":   func(s *vmSnapshot) { s.GlobalNames = s.GlobalNames[:len(s.GlobalNames)-1] },
		"malformed RegExp payload":      func(s *vmSnapshot) { s.Objs[plain].RegExp = &snapRegExp{Source: "[", Flags: "z"} },
		"generator status running":      func(s *vmSnapshot) { s.Objs[genID].Gen.Status = GenRunning },
		"generator parked nil frame":    func(s *vmSnapshot) { s.Objs[genID].Gen.Saved.Frame = nil },
		"WeakMap key past heap":         func(s *vmSnapshot) { s.Objs[wmID].Table[0].Key = snapValue{Kind: KindObj, Obj: pastObj} },
		"WeakMap key max uint32":        func(s *vmSnapshot) { s.Objs[wmID].Table[0].Key = snapValue{Kind: KindObj, Obj: math.MaxUint32} },
		"WeakMap non-object key":        func(s *vmSnapshot) { s.Objs[wmID].Table[0].Key = snapValue{Kind: KindNum, Num: 1} },
		"WeakSet key past heap":         func(s *vmSnapshot) { s.Objs[wsID].Table[0].Key = snapValue{Kind: KindObj, Obj: pastObj} },
		"WeakSet non-object key":        func(s *vmSnapshot) { s.Objs[wsID].Table[0].Key = snapValue{Kind: KindStr, Str: 0} },
		"object proto past heap":        func(s *vmSnapshot) { s.Objs[plain].Proto = pastObj },
		"realm proto past heap":         func(s *vmSnapshot) { s.Realm.ObjectProto = pastObj },
		"GlobalObj past heap":           func(s *vmSnapshot) { s.GlobalObj = pastObj },
		"proxy target past heap":        func(s *vmSnapshot) { s.Objs[proxyID].Proxy.Target = pastObj },
		"proxy handler past heap":       func(s *vmSnapshot) { s.Objs[proxyID].Proxy.Handler = pastObj },
		"promise reaction derived past": func(s *vmSnapshot) { s.Objs[promID].Promise.Reactions[0].Derived = pastObj },
		"promise reaction await bad co": func(s *vmSnapshot) {
			s.Objs[promID].Promise.Reactions[0] = snapReaction{Kind: ReactionAwait, Coroutine: 9}
		},
		"promise site proto past": func(s *vmSnapshot) { s.Objs[promID].Promise.SiteProto = len(s.Protos) + 1 },
		"bytes store past heap":   func(s *vmSnapshot) { s.Objs[bytesID].Bytes.Store = pastObj },
		"bytes store wrong kind":  func(s *vmSnapshot) { s.Objs[bytesID].Bytes.Store = plain },
		"bytes len past storage":  func(s *vmSnapshot) { s.Objs[bytesID].Bytes.Len = 9 },
		"bytes len overflow": func(s *vmSnapshot) {
			s.Objs[bytesID].Bytes.Elem = BytesElemFloat64
			s.Objs[bytesID].Bytes.Len = math.MaxInt
		},
		"BigInt invalid decimal":        func(s *vmSnapshot) { s.Objs[bigID].BigInt = "not-a-bigint" },
		"KindBig pointing to plain obj": func(s *vmSnapshot) { s.Globals[0] = snapValue{Kind: KindBig, Obj: plain} },
		"MapIter target past heap":      func(s *vmSnapshot) { s.Objs[mapIterID].MapIter.Target = pastObj },
		"MapIter negative pos":          func(s *vmSnapshot) { s.Objs[mapIterID].MapIter.Pos = -5 },
		"ExoticIter target past heap":   func(s *vmSnapshot) { s.Objs[exIterID].ExoticIter.Target = pastObj },
		"AsyncFromSync sync past heap":  func(s *vmSnapshot) { s.Objs[afsID].AsyncFromSync.Sync = pastObj },
		"Namespace atom past atoms":     func(s *vmSnapshot) { s.Objs[nsID].Namespace.Name = math.MaxUint32 },
		"Namespace parent past heap":    func(s *vmSnapshot) { s.Objs[nsID].Namespace.Parent = pastObj },
		"Symbol past atoms":             func(s *vmSnapshot) { s.Symbols = append(s.Symbols, math.MaxUint32) },
		"SharedSymbol past atoms":       func(s *vmSnapshot) { s.SharedSymbols = append(s.SharedSymbols, math.MaxUint32) },
		"Names atom past atoms":         func(s *vmSnapshot) { s.Names.Length = math.MaxUint32 },
		"String slots past ceiling":     func(s *vmSnapshot) { s.Strs.Slots = maxSnapStringSlots + 1 },
		"Unregistered host payload kind": func(s *vmSnapshot) {
			s.Objs[plain].Kind = ObjHost
			s.Objs[plain].Host = &snapHost{Kind: "evil.Unknown"}
		},
		"Host payload ref past heap": func(s *vmSnapshot) {
			s.Objs[plain].Kind = ObjHost
			s.Objs[plain].Host = &snapHost{Kind: "test.Host", Refs: []Id{pastObj}}
		},
		"Unknown value kind":            func(s *vmSnapshot) { s.Globals[0] = snapValue{Kind: 250} },
		"Unknown object kind":           func(s *vmSnapshot) { s.Objs[plain].Kind = 250 },
		"FreeCoroutine past coroutines": func(s *vmSnapshot) { s.FreeCoroutines = []uint32{0} },
	}

	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			target := New(RunHost{}, Limits{}, NewStrings())
			target.RegisterHostSnapshot("test.Host", func(HostSnapshot) (any, error) { return struct{}{}, nil })
			target.RegExpRestore = func(pattern, flags string, _ float64) (any, error) {
				return nil, errors.New("bad regexp " + pattern + "/" + flags)
			}
			heapBefore, strsBefore, protosBefore, cellsBefore := target.Heap.Len(), target.Atoms.Len(), len(target.Protos), len(target.Cells)

			err := target.RestoreSnapshot(corruptSnapshot(t, blob, mutate), nil)
			if !errors.Is(err, ErrSnapshotCorrupt) {
				t.Fatalf("RestoreSnapshot = %v, want ErrSnapshotCorrupt", err)
			}
			if target.Heap.Len() != heapBefore || target.Atoms.Len() != strsBefore || len(target.Protos) != protosBefore || len(target.Cells) != cellsBefore {
				t.Fatal("refused corrupt snapshot mutated the target VM")
			}
		})
	}
}

// TestRestoreSnapshotRejectsRopeAtomBomb checks that a small snapshot whose
// atoms or Map keys reference many ropes over one large leaf fails closed
// before flattening allocates gigabytes.
func TestRestoreSnapshotRejectsRopeAtomBomb(t *testing.T) {
	// Start from a minimal valid snapshot, then inject a 64 KiB leaf doubled
	// to an 8 MiB rope and 16 distinct 16 MiB ropes (256 MiB total expansion).
	v := New(RunHost{}, Limits{}, NewStrings())
	blob, err := v.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}

	addBombRopes := func(s *vmSnapshot) []StrID {
		base := StrID(s.Strs.Slots)
		leaf := strings.Repeat("A", 64<<10)
		s.Strs.Chunks = append(s.Strs.Chunks, leaf)
		chunkIdx := uint(len(s.Strs.Chunks))
		s.Strs.IDs = append(s.Strs.IDs, base)
		s.Strs.Chunk = append(s.Strs.Chunk, chunkIdx)
		s.Strs.Off = append(s.Strs.Off, 0)
		s.Strs.Len = append(s.Strs.Len, uint(len(leaf)))

		// Double 7 times: 64 KiB -> 8 MiB.
		cur := base
		for range 7 {
			next := cur + 1
			s.Strs.Ropes = append(s.Strs.Ropes, snapRope{ID: next, Left: cur, Right: cur, Measured: true})
			cur = next
		}

		// Create 16 distinct 16 MiB ropes (256 MiB cumulative if flattened).
		bombIDs := make([]StrID, 0, 16)
		half := cur
		for range 16 {
			cur++
			s.Strs.Ropes = append(s.Strs.Ropes, snapRope{ID: cur, Left: half, Right: half, Measured: true})
			bombIDs = append(bombIDs, cur)
		}
		s.Strs.Slots = uint(cur) + 1
		return bombIDs
	}

	for name, mutate := range map[string]func(*vmSnapshot){
		"atom rope bomb": func(s *vmSnapshot) {
			bombIDs := addBombRopes(s)
			s.AtomStrs = append(s.AtomStrs, bombIDs...)
		},
		"map key rope bomb": func(s *vmSnapshot) {
			bombIDs := addBombRopes(s)
			entries := make([]snapMapEntry, len(bombIDs))
			for i, sid := range bombIDs {
				entries[i] = snapMapEntry{Key: snapValue{Kind: KindStr, Str: sid}, Val: snapValue{Kind: KindNum, Num: 1}}
			}
			s.Objs = append(s.Objs, snapObj{Proto: NoID, Kind: ObjMap, Table: entries})
		},
	} {
		t.Run(name, func(t *testing.T) {
			bombBlob := corruptSnapshot(t, blob, mutate)
			if len(bombBlob) > 256<<10 {
				t.Fatalf("bomb blob unexpectedly large: %d bytes", len(bombBlob))
			}

			// Measure allocated bytes during restore to confirm zero flattening blowup.
			var before, after runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&before)
			target := New(RunHost{}, Limits{}, NewStrings())
			err := target.RestoreSnapshot(bombBlob, nil)
			runtime.ReadMemStats(&after)

			if !errors.Is(err, ErrSnapshotCorrupt) {
				t.Fatalf("RestoreSnapshot = %v, want ErrSnapshotCorrupt", err)
			}
			allocDelta := after.TotalAlloc - before.TotalAlloc
			if allocDelta > 32<<20 {
				t.Fatalf("rope bomb allocated %d bytes before failing, want < 32 MiB", allocDelta)
			}
		})
	}
}

// TestMeasureRopesLinearOnSharedChunks checks that measureRopes handles
// thousands of overlapping flat substrings of one large chunk in linear time
// and matches UnitLen exactly for ASCII, UTF-8, lone-surrogate marks, and
// unaligned mid-token slices.
func TestMeasureRopesLinearOnSharedChunks(t *testing.T) {
	// Test both ASCII and non-ASCII chunks with 3000 overlapping suffixes.
	for name, chunk := range map[string]string{
		"ascii":     strings.Repeat("abcdefgh", 32<<10),
		"utf8":      strings.Repeat("a€😀z", 24<<10),
		"surrogate": strings.Repeat("a"+EncodeLoneSurrogate(0xD83D)+"b"+string(LoneSurrogateMark)+string(LoneSurrogateMark)+"c", 16<<10),
	} {
		t.Run(name, func(t *testing.T) {
			// Build 2500 overlapping slices from chunk and wrap each in a measured rope.
			const slicesN = 2500
			snap := snapStrings{
				Chunks: []string{chunk},
				IDs:    make([]StrID, 0, slicesN+1),
				Chunk:  make([]uint, 0, slicesN+1),
				Off:    make([]uint, 0, slicesN+1),
				Len:    make([]uint, 0, slicesN+1),
				Ropes:  make([]snapRope, 0, slicesN),
			}
			// Slot 0 is a 1-byte leaf to pair with each slice.
			snap.IDs = append(snap.IDs, 0)
			snap.Chunk = append(snap.Chunk, 1)
			snap.Off = append(snap.Off, 0)
			snap.Len = append(snap.Len, 1)

			// Pick valid boundaries plus a few deliberately unaligned byte offsets.
			for i := range slicesN {
				off := i
				if off >= len(chunk)-1 {
					off = i % (len(chunk) - 1)
				}
				id := StrID(i + 1)
				snap.IDs = append(snap.IDs, id)
				snap.Chunk = append(snap.Chunk, 1)
				snap.Off = append(snap.Off, uint(off))
				snap.Len = append(snap.Len, uint(len(chunk)-off))
			}
			for i := range slicesN {
				rid := StrID(slicesN + 1 + i)
				snap.Ropes = append(snap.Ropes, snapRope{ID: rid, Left: StrID(i + 1), Right: 0, Measured: true})
			}
			snap.Slots = uint(2*slicesN + 1)

			// Decode and ensure linear-time completion.
			start := time.Now()
			var st Strings
			if err := snap.decode(&st); err != nil {
				t.Fatalf("decode failed: %v", err)
			}
			if elapsed := time.Since(start); elapsed > 2*time.Second {
				t.Fatalf("measureRopes took %v on %d overlapping slices (quadratic regression)", elapsed, slicesN)
			}

			// Spot-check exact UTF-16 unit lengths on both aligned and unaligned slices.
			for _, idx := range []int{0, 1, 2, 3, 4, 5, 7, 13, 127, 999, slicesN - 1} {
				rid := StrID(slicesN + 1 + idx)
				e := st.bufs.At(int(rid))
				if e.units == 0 {
					t.Fatalf("rope %d lost its measured UTF-16 length", rid)
				}
				gotUnits := int(e.units - 1)
				wantUnits := UnitLen(st.bufs.At(idx+1).Text) + UnitLen(st.bufs.At(0).Text)
				if gotUnits != wantUnits {
					t.Fatalf("slice %d (off=%d): measured %d units, want %d", idx, snap.Off[idx+1], gotUnits, wantUnits)
				}
			}
		})
	}
}

// TestRestoreSnapshotAdversarialFuzzCorpus mutates a valid snapshot with
// random truncations, header flips, bit flips, and random gob field values,
// asserting that RestoreSnapshot never panics.
func TestRestoreSnapshotAdversarialFuzzCorpus(t *testing.T) {
	// Capture a non-trivial snapshot as the mutation seed.
	v := New(RunHost{}, Limits{}, NewStrings())
	fp := &FuncProto{Name: v.Atoms.Intern("seed"), Code: []Op{{Code: OpUndef}, {Code: OpReturn}}, ICSlots: make([]ICSlot, 1)}
	v.Protos = append(v.Protos, fp)
	c := v.newCell()
	v.Cells[c] = StrValue(v.Atoms.Alloc("hello"))
	p := v.NewPromise()
	v.AddReaction(p, Reaction{Kind: ReactionThen, Derived: v.NewPromise()})
	v.GlobalNames = append(v.GlobalNames, v.Names.Value, v.Names.Value)
	v.Globals = append(v.Globals, ObjValue(p), bindingValue(c, BindingLet))
	seed, err := v.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}

	// Run 250 deterministic adversarial byte-level mutations.
	rng := rand.New(rand.NewPCG(20261229, 42))
	for i := range 250 {
		mut := slices.Clone(seed)
		switch i % 4 {
		case 0:
			// Truncate at a random offset.
			mut = mut[:rng.IntN(len(mut))]
		case 1:
			// Corrupt random bytes inside the header and payload.
			for range 1 + rng.IntN(8) {
				mut[rng.IntN(len(mut))] ^= byte(1 + rng.IntN(255))
			}
		case 2:
			// Corrupt build length to large uint16 values.
			binary.LittleEndian.PutUint16(mut[12:14], uint16(rng.IntN(65536)))
		case 3:
			// Replace payload after header with random gob-like noise.
			end := 14 + len(snapshotBuild())
			noise := make([]byte, rng.IntN(128))
			for j := range noise {
				noise[j] = byte(rng.IntN(256))
			}
			mut = append(slices.Clone(seed[:end]), noise...)
		}

		// Restore must never panic.
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("iteration %d panicked: %v", i, r)
				}
			}()
			target := New(RunHost{}, Limits{}, NewStrings())
			_ = target.RestoreSnapshot(mut, nil)
		}()
	}

	// Also verify gob-level random struct corruption never panics.
	end := 14 + len(snapshotBuild())
	var base vmSnapshot
	if err := gob.NewDecoder(bytes.NewReader(seed[end:])).Decode(&base); err != nil {
		t.Fatal(err)
	}
	for i := range 50 {
		var snap vmSnapshot
		if err := gob.NewDecoder(bytes.NewReader(seed[end:])).Decode(&snap); err != nil {
			t.Fatal(err)
		}
		if len(snap.Objs) > 0 {
			idx := rng.IntN(len(snap.Objs))
			snap.Objs[idx].Proto = Id(rng.Uint32())
			snap.Objs[idx].Kind = ObjKind(rng.IntN(40))
		}
		if len(snap.Protos) > 0 {
			snap.Protos[0].ICLen = rng.Uint32()
			snap.Protos[0].Src = rng.Uint32()
		}
		buf := bytes.NewBuffer(bytes.Clone(seed[:end]))
		if err := gob.NewEncoder(buf).Encode(&snap); err != nil {
			t.Fatal(err)
		}
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("gob iteration %d panicked: %v", i, r)
				}
			}()
			target := New(RunHost{}, Limits{}, NewStrings())
			_ = target.RestoreSnapshot(buf.Bytes(), nil)
		}()
	}
}

// bigIntFromString parses decimal s into a *big.Int for test fixtures.
func bigIntFromString(t *testing.T, s string) *big.Int {
	t.Helper()
	bi, ok := new(big.Int).SetString(s, 10)
	if !ok {
		t.Fatalf("bad big.Int %q", s)
	}
	return bi
}
