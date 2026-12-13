package sessions

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestLiveSessionEnterLimitsPanicAndJobs(t *testing.T) {
	// Start a LiveSession and verify basic EnterVal execution and microtask draining.
	rt := NewRuntime()
	sess, diag := rt.StartLiveSession(Code{}, ProgramOptions{})
	if diag != nil {
		t.Fatalf("StartLiveSession failed: %v", diag)
	}
	defer sess.Close()

	var jobRan bool
	val, diag := EnterVal(sess, func(ctx *HostCtx) int {
		ctx.vm.PendingJobs = append(ctx.vm.PendingJobs, func(_ *VM) { jobRan = true })
		return 99
	})
	if diag != nil || val != 99 || !jobRan {
		t.Fatalf("unexpected EnterVal: val=%d diag=%v jobRan=%v", val, diag, jobRan)
	}

	// Invalid limits in EnterWith must be rejected without poisoning the session.
	zero := uint64(0)
	badDiag := sess.EnterWith(Limits{TimeoutMs: &zero}, func(_ *HostCtx) {})
	if badDiag == nil || sess.IsFatal() {
		t.Fatalf("expected invalid limits diagnostic without fatal state: diag=%v fatal=%v", badDiag, sess.IsFatal())
	}

	// Temporary limits in EnterWith are enforced and restored afterwards.
	timeout := uint64(100)
	slice := uint64(10)
	okDiag := sess.EnterWith(Limits{TimeoutMs: &timeout, SliceMs: &slice, Clock: ClockThreadCPU}, func(ctx *HostCtx) {
		if ctx.vm.Limits.TimeoutMs == nil || *ctx.vm.Limits.TimeoutMs != 100 {
			t.Error("expected temporary timeout_ms inside EnterWith")
		}
	})
	if okDiag != nil {
		t.Fatalf("EnterWith failed: %v", okDiag)
	}
	if sess.vm().Limits.TimeoutMs != nil || sess.vm().Slice != nil {
		t.Fatal("expected session limits and slice to be restored after EnterWith")
	}

	// Panic inside Enter must be caught, mark session fatal, and stick on subsequent calls.
	panicDiag := sess.Enter(func(_ *HostCtx) { panic("host crash") })
	if panicDiag == nil || !sess.IsFatal() {
		t.Fatalf("expected panic to produce sticky fatal error: diag=%v fatal=%v", panicDiag, sess.IsFatal())
	}
	again := sess.Enter(func(_ *HostCtx) { t.Fatal("must not run after fatal") })
	if again == nil {
		t.Fatal("expected subsequent Enter to return sticky fatal error")
	}
}

func TestLiveSessionRootsLocalFnAndTypedData(t *testing.T) {
	// Start two LiveSessions to verify root and local_fn isolation between sessions.
	rt := NewRuntime()
	s1, diag := rt.StartLiveSession(Code{}, ProgramOptions{})
	if diag != nil {
		t.Fatalf("s1 start failed: %v", diag)
	}
	defer s1.Close()
	s2, diag := rt.StartLiveSession(Code{}, ProgramOptions{})
	if diag != nil {
		t.Fatalf("s2 start failed: %v", diag)
	}
	defer s2.Close()

	// Pin an object, verify it survives full GC, and verify cross-session/stale root rejection.
	var r1 Root
	diag = s1.Enter(func(ctx *HostCtx) {
		o := ctx.Object()
		_ = ctx.Set(o, "tag", ctx.String("kept"))
		var ok bool
		r1, ok = ctx.Root(o)
		if !ok {
			t.Fatal("expected Root to succeed")
		}
	})
	if diag != nil {
		t.Fatalf("Enter failed: %v", diag)
	}
	s1.CollectGarbage()
	s1.Enter(func(ctx *HostCtx) {
		got, ok := ctx.GetRoot(r1)
		if !ok {
			t.Fatal("expected rooted object to survive full GC")
		}
		tag, _ := ctx.Get(got, "tag")
		if s, _ := ctx.Text(tag); s != "kept" {
			t.Fatalf("expected 'kept', got %q", s)
		}
	})
	s2.Enter(func(ctx *HostCtx) {
		if _, ok := ctx.GetRoot(r1); ok {
			t.Fatal("expected foreign root to be rejected in s2")
		}
	})

	// Unroot and re-pin in the same slot to confirm ABA generation invalidates old Root.
	s1.Unroot([]Root{r1})
	s1.Enter(func(ctx *HostCtx) {
		if _, ok := ctx.GetRoot(r1); ok {
			t.Fatal("expected unrooted handle to resolve to false")
		}
		o2 := ctx.Object()
		r2, ok := ctx.Root(o2)
		if !ok || r2 == r1 {
			t.Fatalf("expected reused slot to have bumped generation: r1=%+v r2=%+v", r1, r2)
		}
		ctx.Unroot(r2)
	})

	// Create and call a LocalFn, then drop references and verify GC reclaims its slot.
	var called int
	var fnRoot Root
	s1.Enter(func(ctx *HostCtx) {
		fn, err := ctx.LocalFn("inc", func(_ *HostCtx, args Args) (Val, error) {
			n, _ := args.Get(0).AsFloat64()
			called++
			return Num(n + 1), nil
		})
		if err != nil {
			t.Fatalf("LocalFn failed: %v", err)
		}
		res, err := ctx.Call(fn, Undefined(), []Val{Num(9)})
		if err != nil {
			t.Fatalf("calling LocalFn failed: %v", err)
		}
		if n, _ := res.AsFloat64(); n != 10 || called != 1 {
			t.Fatalf("unexpected LocalFn result: %v called=%d", res, called)
		}
		fnRoot, _ = ctx.Root(fn)
	})
	s1.Unroot([]Root{fnRoot})
	s1.CollectGarbage()
	store := getLiveStore(s1.liveID())
	if len(store.fnFree) == 0 {
		t.Fatal("expected unrooted LocalFn slot to be reclaimed by GC")
	}

	// Verify typed host data storage, mutation, and lookup on LiveSession and HostCtx.
	type hostCounter struct{ count int }
	SetSessionData(s1, hostCounter{count: 5})
	c, ok := WithSessionData(s1, func(hc *hostCounter) int { return hc.count })
	if !ok || c != 5 {
		t.Fatalf("expected 5, got %d %v", c, ok)
	}
	_, ok = WithSessionDataMut(s1, func(hc *hostCounter) int {
		hc.count += 3
		return hc.count
	})
	if !ok {
		t.Fatal("expected WithSessionDataMut ok")
	}
	s1.Enter(func(ctx *HostCtx) {
		got, ok := WithCtxData(ctx, func(hc *hostCounter) int { return hc.count })
		if !ok || got != 8 {
			t.Fatalf("expected 8 from HostCtx, got %d %v", got, ok)
		}
		SetCtxData(ctx, "hello-data")
		var raw string
		if !ctx.WithData(reflect.TypeOf(""), func(v any) { raw = v.(string) }) || raw != "hello-data" {
			t.Fatalf("expected hello-data, got %q", raw)
		}
	})
}

func TestLiveSessionLogsRejectionsStatsAndEval(t *testing.T) {
	// Verify TakeLogs, TakeUnhandledRejections, HeapBytes, AllocatedBytes, and EvalModule.
	rt := NewRuntime()
	sess, diag := rt.StartLiveSession(Code{}, ProgramOptions{})
	if diag != nil {
		t.Fatalf("StartLiveSession failed: %v", diag)
	}
	defer sess.Close()

	vm := sess.vm()
	vm.Host.Logs = append(vm.Host.Logs, "line1", "line2")
	vm.Host.Unhandled = append(vm.Host.Unhandled, UnhandledRejection{
		Promise: vm.Alloc(Obj{Kind: ObjPromise}),
		Reason:  vm.TypeErrorVal("rejected boom"),
	})

	logs := sess.TakeLogs()
	if len(logs) != 2 || logs[0] != "line1" || len(sess.TakeLogs()) != 0 {
		t.Fatalf("unexpected TakeLogs: %v", logs)
	}
	rejs := sess.TakeUnhandledRejections()
	if len(rejs) != 1 || rejs[0] != "TypeError: rejected boom" || len(sess.TakeUnhandledRejections()) != 0 {
		t.Fatalf("unexpected TakeUnhandledRejections: %v", rejs)
	}

	if sess.HeapBytes() <= 0 || sess.AllocatedBytes().TotalBytes <= 0 {
		t.Fatal("expected positive HeapBytes and AllocatedBytes")
	}
	out := sess.EvalModule("RETURN_NUM: 42", "num.js")
	if out.Err != nil || out.Value != 42.0 {
		t.Fatalf("unexpected EvalModule: %+v", out)
	}
	sess.GCStep()
}

func TestDoomedValuesRejectedInSweepWeakAndSweep(t *testing.T) {
	// Mirror the reference test verifying doomed objects are rejected during SweepWeak and Sweep.
	rt := NewRuntime()
	sess, diag := rt.StartLiveSession(Code{}, ProgramOptions{})
	if diag != nil {
		t.Fatalf("StartLiveSession failed: %v", diag)
	}
	defer sess.Close()

	// Pin a live object and allocate enough transient objects so Sweep spans multiple steps.
	vm := sess.vm()
	liveObj := vm.Alloc(Obj{Kind: ObjOrdinary, Flags: FlagFrozen})
	liveRoot, ok := vm.Live.Insert(ValueObj(liveObj))
	if !ok {
		t.Fatal("expected Insert to succeed")
	}
	vm.GCCollectFull()
	for i := 0; i < 600; i++ {
		vm.Alloc(Obj{Kind: ObjOrdinary})
	}
	doomedObj := vm.Alloc(Obj{Kind: ObjOrdinary, Flags: FlagFrozen})

	// Step GC incrementally and verify doomedObj is rejected while liveObj remains valid.
	var sawDoomed, sawLiveBehindSweep bool
	vm.GCStart()
	for step := 0; step < 1000; step++ {
		if vm.GCIsDoomed(ValueObj(doomedObj)) {
			sawDoomed = true
			ctx := NewHostCtx(vm, nil)
			doomedVal := ValOf(ValueObj(doomedObj))
			if _, ok := ctx.Root(doomedVal); ok {
				t.Fatal("expected Root to reject doomed object")
			}
			if ctx.IsFrozen(doomedVal) {
				t.Fatal("expected IsFrozen to reject doomed object")
			}
			if _, ok := ctx.ObjectID(doomedVal); ok {
				t.Fatal("expected ObjectID to reject doomed object")
			}
			kept, ok := ctx.GetRoot(liveRoot)
			if !ok || !ctx.IsFrozen(kept) {
				t.Fatal("expected live root to remain valid and frozen")
			}
			synthetic, _ := vm.Live.Insert(ValueObj(doomedObj))
			if _, ok := ctx.GetRoot(synthetic); ok {
				t.Fatal("expected GetRoot to reject synthetic root pointing to doomed object")
			}
			ctx.Unroot(synthetic)
		}
		if !vm.GCIsDoomed(ValueObj(liveObj)) && vm.GCInSweepPast(liveObj) {
			sawLiveBehindSweep = true
			ctx := NewHostCtx(vm, nil)
			if _, ok := ctx.GetRoot(liveRoot); !ok {
				t.Fatal("expected live root behind sweep cursor to resolve")
			}
		}
		if vm.GCStepOne() {
			break
		}
	}
	if !sawDoomed {
		t.Fatal("expected to observe doomed object during SweepWeak/Sweep")
	}
	if !sawLiveBehindSweep {
		t.Fatal("expected to observe live object behind sweep cursor")
	}
	sess.Unroot([]Root{liveRoot})
}

func TestEnterWithoutMicrotasksRunsSingleGCStep(t *testing.T) {
	// Start an incremental GC cycle, enter with allocations and no microtasks, and verify GC stays pending.
	rt := NewRuntime()
	sess, diag := rt.StartLiveSession(Code{}, ProgramOptions{})
	if diag != nil {
		t.Fatalf("StartLiveSession failed: %v", diag)
	}
	defer sess.Close()

	sess.vm().GCStart()
	diag = sess.Enter(func(ctx *HostCtx) {
		for i := 0; i < 600; i++ {
			_ = ctx.Object()
		}
	})
	if diag != nil {
		t.Fatalf("Enter failed: %v", diag)
	}
	if !sess.vm().GCPending() {
		t.Fatal("expected incremental GC to remain pending after single exit step")
	}
}

func TestLocalFnOutsideLiveSessionFails(t *testing.T) {
	// Verify LocalFn returns a TypeError when invoked on a non-live VM.
	vm := NewVM(Limits{})
	ctx := NewHostCtx(vm, nil)
	_, err := ctx.LocalFn("nope", func(_ *HostCtx, _ Args) (Val, error) {
		return Undefined(), nil
	})
	if err == nil {
		t.Fatal("expected error calling LocalFn outside LiveSession")
	}
	tv, ok := ThrownVal(err)
	if !ok || !strings.Contains(ctx.FormatVal(tv), "LiveSession") {
		t.Fatalf("expected TypeError mentioning LiveSession, got %v", err)
	}
}

func TestLiveSessionDataMethodsDedupAndObjIdSweep(t *testing.T) {
	// Exercise EnterValWith, SetData/WithData/WithDataMut, AllocatedBytesDedup, and ObjIds Forget/TableBytes.
	rt := NewRuntime()
	sess, diag := rt.StartLiveSession(Code{}, ProgramOptions{})
	if diag != nil {
		t.Fatalf("StartLiveSession failed: %v", diag)
	}
	defer sess.Close()

	// Test EnterValWith and non-generic SetData / WithData / WithDataMut on LiveSession and HostCtx.
	sess.SetData(10)
	var seenInt int
	if !sess.WithData(reflect.TypeOf(0), func(v any) { seenInt = v.(int) }) || seenInt != 10 {
		t.Fatalf("expected 10, got %d", seenInt)
	}
	if !sess.WithDataMut(reflect.TypeOf(0), func(p *any) { *p = (*p).(int) + 5 }) {
		t.Fatal("expected WithDataMut ok")
	}
	got, diag := EnterValWith(sess, Limits{}, func(ctx *HostCtx) int {
		ctx.SetData("ctx-val")
		_ = ctx.WithDataMut(reflect.TypeOf(""), func(p *any) { *p = (*p).(string) + "!" })
		res, _ := WithCtxDataMut(ctx, func(n *int) int {
			*n += 1
			return *n
		})
		// Assign an ObjectID to an unrooted object so GC exercises ObjIds.Forget and TableBytes.
		tmp := ctx.Object()
		_, _ = ctx.ObjectID(tmp)
		return res
	})
	if diag != nil || got != 16 {
		t.Fatalf("expected 16, got %d diag=%v", got, diag)
	}

	seen := make(map[uintptr]struct{})
	if sess.AllocatedBytesDedup(seen).TotalBytes <= 0 {
		t.Fatal("expected positive AllocatedBytesDedup")
	}
	sess.CollectGarbage()
}

func startLive(t *testing.T, opts ProgramOptions) *LiveSession {
	t.Helper()
	sess, diag := NewRuntime().StartLiveSession(Code{}, opts)
	if diag != nil {
		t.Fatalf("StartLiveSession failed: %v", diag)
	}
	t.Cleanup(sess.Close)
	return sess
}

func TestNextGenWraps(t *testing.T) {
	if nextGen(math.MaxUint32) != 1 {
		t.Fatal("expected nextGen(MaxUint32) == 1")
	}
	if nextGen(1) != 2 || nextGen(0) != 1 {
		t.Fatal("expected nextGen to increment")
	}
	if nextLiveID() == 0 {
		t.Fatal("expected non-zero live ID")
	}
}

func TestLiveStoreHelpersEdgeCases(t *testing.T) {
	const missing = uint64(math.MaxUint64)
	if _, _, ok := insertLocalFn(missing, nil); ok {
		t.Fatal("expected insertLocalFn on unknown store to fail")
	}
	if lookupLocalFn(missing, 0, 1) != nil {
		t.Fatal("expected lookup on unknown store to fail")
	}
	if liveStoreBytesFor(missing) != 0 {
		t.Fatal("expected zero bytes for unknown store")
	}
	storeSetData(missing, 1) // ignored
	if storeWithData(missing, reflect.TypeOf(0), func(any) {}) || storeWithDataMut(missing, reflect.TypeOf(0), func(*any) {}) {
		t.Fatal("expected data access on unknown store to fail")
	}
	reclaimLocalFns([]reclaimedLocalFn{{liveID: missing, slot: 0, generation: 1}}) // ignored

	sess := startLive(t, ProgramOptions{})
	id := sess.liveID()
	fn := func(*HostCtx, Args) (Val, error) { return Undefined(), nil }
	slot, gen, ok := insertLocalFn(id, fn)
	if !ok || slot != 0 || gen != 1 {
		t.Fatalf("unexpected first insert: slot=%d gen=%d ok=%v", slot, gen, ok)
	}
	if lookupLocalFn(id, slot, 0) != nil || lookupLocalFn(id, slot+5, gen) != nil || lookupLocalFn(id, slot, gen+1) != nil {
		t.Fatal("expected zero generation, out-of-range slot, and stale generation lookups to fail")
	}
	if lookupLocalFn(id, slot, gen) == nil {
		t.Fatal("expected valid lookup to succeed")
	}

	// Stale-generation and out-of-range reclaims are ignored.
	reclaimLocalFns([]reclaimedLocalFn{{liveID: id, slot: slot, generation: gen + 1}, {liveID: id, slot: 99, generation: 1}})
	store := getLiveStore(id)
	if len(store.fnFree) != 0 || store.fns[slot].generation != gen {
		t.Fatal("expected mismatched reclaims to be ignored")
	}
	reclaimLocalFns([]reclaimedLocalFn{{liveID: id, slot: slot, generation: gen}})
	reclaimLocalFns([]reclaimedLocalFn{{liveID: id, slot: slot, generation: gen}}) // second reclaim is a no-op
	if len(store.fnFree) != 1 || store.fns[slot].generation != 2 || store.fns[slot].fn != nil {
		t.Fatalf("expected single reclaim with bumped generation, free=%v gen=%d", store.fnFree, store.fns[slot].generation)
	}

	// Reinsertion reuses the freed slot with its bumped generation.
	slot2, gen2, ok := insertLocalFn(id, fn)
	if !ok || slot2 != slot || gen2 != 2 || len(store.fnFree) != 0 {
		t.Fatalf("expected slot reuse with gen 2, got slot=%d gen=%d", slot2, gen2)
	}
	if lookupLocalFn(id, slot, gen) != nil {
		t.Fatal("expected old generation to remain invalid after reuse")
	}
	slot3, gen3, _ := insertLocalFn(id, fn)
	if slot3 != 1 || gen3 != 1 {
		t.Fatalf("expected fresh slot 1 gen 1, got %d %d", slot3, gen3)
	}

	// storeSetData ignores nil and storeWith* reject nil types.
	before := len(store.data)
	storeSetData(id, nil)
	if len(store.data) != before {
		t.Fatal("expected nil data to be ignored")
	}
	if storeWithData(id, nil, func(any) {}) || storeWithDataMut(id, nil, func(*any) {}) {
		t.Fatal("expected nil type lookups to fail")
	}
}

func TestLiveStoreBytesAndObjIdsTableBytes(t *testing.T) {
	sess := startLive(t, ProgramOptions{})
	id := sess.liveID()
	base := liveStoreBytesFor(id)
	if base <= 0 {
		t.Fatal("expected positive base live store bytes")
	}
	type bytesProbe struct{}
	sess.SetData(bytesProbe{})
	if got := liveStoreBytesFor(id); got != base+liveDataEntryBytes {
		t.Fatalf("expected one data entry to add %d bytes, got %d", liveDataEntryBytes, got-base)
	}
	if sess.AllocatedBytes().LiveStoreBytes != base+liveDataEntryBytes {
		t.Fatal("expected AllocatedBytes to report live store bytes")
	}

	o := NewObjIds()
	empty := o.TableBytes()
	o.GetOrAssign(1)
	o.GetOrAssign(2)
	if o.TableBytes() != empty+2*objIDEntryBytes {
		t.Fatalf("expected %d bytes per ObjIds entry", objIDEntryBytes)
	}
	o.Forget(1)
	if o.TableBytes() != empty+objIDEntryBytes {
		t.Fatal("expected Forget to shrink ObjIds table bytes")
	}
	if o.GetOrAssign(2) != 2 || o.GetOrAssign(1) != 3 {
		t.Fatal("expected stable IDs and fresh ID after Forget")
	}

	// Identity counter wraps past zero.
	o.next = math.MaxUint64
	if o.GetOrAssign(10) != math.MaxUint64 || o.next != 1 {
		t.Fatalf("expected wrap to 1, next=%d", o.next)
	}
}

func TestLiveRootsTable(t *testing.T) {
	lr := NewLiveRoots()
	defer unregisterLiveStore(lr.liveID)
	if getLiveStore(lr.liveID) == nil {
		t.Fatal("expected NewLiveRoots to register a live store")
	}
	r1, ok := lr.Insert(ValueNum(1))
	if !ok || r1.slot != 0 || r1.generation != 1 || r1.liveID != lr.liveID {
		t.Fatalf("unexpected first root %+v", r1)
	}
	r2, _ := lr.Insert(ValueNum(2))
	if v, ok := lr.Get(r2); !ok || v.Num != 2 {
		t.Fatal("expected Get to resolve r2")
	}
	if len(lr.Values()) != 2 {
		t.Fatal("expected two pinned values")
	}

	// Invalid roots are rejected by Get and ignored by Remove.
	bad := []Root{
		{liveID: lr.liveID + 1, slot: 0, generation: 1},
		{liveID: lr.liveID, slot: 0, generation: 0},
		{liveID: lr.liveID, slot: 9, generation: 1},
		{liveID: lr.liveID, slot: 0, generation: 2},
	}
	for _, b := range bad {
		if _, ok := lr.Get(b); ok {
			t.Fatalf("expected Get to reject %+v", b)
		}
		lr.Remove(b)
	}
	if len(lr.free) != 0 {
		t.Fatal("expected invalid removes to be ignored")
	}

	lr.Remove(r1)
	lr.Remove(r1) // double remove is a no-op
	if len(lr.free) != 1 || len(lr.Values()) != 1 {
		t.Fatalf("expected one freed slot, free=%v", lr.free)
	}
	if _, ok := lr.Get(r1); ok {
		t.Fatal("expected removed root to be stale")
	}
	r3, _ := lr.Insert(ValueNum(3))
	if r3.slot != r1.slot || r3.generation != 2 || len(lr.free) != 0 {
		t.Fatalf("expected slot reuse with bumped generation, got %+v", r3)
	}

	// Generation wraps from MaxUint32 to 1, skipping zero.
	lr.pinned[r3.slot].generation = math.MaxUint32
	lr.Remove(Root{liveID: lr.liveID, slot: r3.slot, generation: math.MaxUint32})
	if lr.pinned[r3.slot].generation != 1 {
		t.Fatalf("expected wrapped generation 1, got %d", lr.pinned[r3.slot].generation)
	}

	before := lr.TableBytes()
	lr.fnFree = append(lr.fnFree, 1)
	if lr.TableBytes() <= before {
		t.Fatal("expected fnFree capacity to count toward TableBytes")
	}
}

func TestCallLocalRejectsAndReportsErrors(t *testing.T) {
	// A VM without live roots rejects any local call.
	plain := NewVM(Limits{})
	_, errVal := CallLocal(plain, 1, 0, 1, ValueUndef(), nil, "")
	if errVal == nil || FormatValReadonly(plain, *errVal) != "TypeError: Local host function does not belong to this LiveSession." {
		t.Fatalf("unexpected non-live rejection: %v", errVal)
	}

	sess := startLive(t, ProgramOptions{})
	vm := sess.vm()
	id := sess.liveID()

	// Cross-session liveID is rejected.
	_, errVal = CallLocal(vm, id+1000, 0, 1, ValueUndef(), nil, "")
	if errVal == nil || !strings.Contains(FormatValReadonly(vm, *errVal), "does not belong") {
		t.Fatal("expected cross-session rejection")
	}

	// Watched label sync accounting and argument/receiver plumbing.
	var depthInside int
	var callID uint64
	slot, gen, _ := insertLocalFn(id, func(ctx *HostCtx, args Args) (Val, error) {
		depthInside = ctx.vm.Host.SyncDepth
		callID = ctx.vm.Host.NextCallID
		n, _ := args.Get(0).AsFloat64()
		this, _ := args.This().AsFloat64()
		return Num(n + this), nil
	})
	startCalls := vm.Host.NextCallID
	res, errVal := CallLocal(vm, id, slot, gen, ValueNum(100), []Value{ValueNum(5)}, "watched")
	if errVal != nil || res.Num != 105 {
		t.Fatalf("unexpected result: %+v %v", res, errVal)
	}
	if depthInside != 1 || callID != startCalls+1 || vm.Host.SyncDepth != 0 {
		t.Fatalf("expected watched sync accounting: depth=%d callID=%d", depthInside, callID)
	}
	_, _ = CallLocal(vm, id, slot, gen, ValueUndef(), nil, "")
	if depthInside != 0 || vm.Host.NextCallID != startCalls+1 {
		t.Fatal("expected unlabeled call not to enter sync tracking")
	}

	// Reclaimed closure is rejected.
	reclaimLocalFns([]reclaimedLocalFn{{liveID: id, slot: slot, generation: gen}})
	_, errVal = CallLocal(vm, id, slot, gen, ValueUndef(), nil, "")
	if errVal == nil || FormatValReadonly(vm, *errVal) != "TypeError: Local host function has been reclaimed." {
		t.Fatal("expected reclaimed rejection")
	}

	// ThrownError propagates the exact value; plain errors become Error objects.
	thrown := ValOf(vm.RangeErrorVal("exact"))
	s2, g2, _ := insertLocalFn(id, func(*HostCtx, Args) (Val, error) { return Val{}, &ThrownError{Val: thrown} })
	_, errVal = CallLocal(vm, id, s2, g2, ValueUndef(), nil, "lbl")
	if errVal == nil || *errVal != thrown.v || vm.Host.SyncDepth != 0 {
		t.Fatal("expected thrown value to propagate unchanged")
	}
	s3, g3, _ := insertLocalFn(id, func(*HostCtx, Args) (Val, error) { return Val{}, errors.New("plain fail") })
	_, errVal = CallLocal(vm, id, s3, g3, ValueUndef(), nil, "")
	if errVal == nil || FormatValReadonly(vm, *errVal) != "Error: plain fail" {
		t.Fatalf("expected plain error converted to Error, got %v", errVal)
	}
}

func TestStartLiveSessionFailureUnregistersStore(t *testing.T) {
	rt := NewRuntime()
	sess, diag := rt.StartLiveSession(Code{Source: "SYNTAX_ERROR: nope", Name: "bad.js"}, ProgramOptions{})
	if sess != nil || diag == nil || diag.Kind != DiagnosticParseError {
		t.Fatalf("expected parse diagnostic, got sess=%v diag=%v", sess, diag)
	}
	if getLiveStore(nextLiveIDCounter.Load()) != nil {
		t.Fatal("expected failed startup to unregister the live store")
	}

	sess, diag = rt.StartLiveSession(Code{Source: "THROW: kaboom", Name: "t.js"}, ProgramOptions{})
	if sess != nil || diag == nil || diag.Kind != DiagnosticRuntimeError || diag.Message != "Error: kaboom" {
		t.Fatalf("expected runtime diagnostic, got %v", diag)
	}
	if getLiveStore(nextLiveIDCounter.Load()) != nil {
		t.Fatal("expected failed startup to unregister the live store")
	}

	// Successful startup drops durable exports but keeps the store registered.
	ok, diag := rt.StartLiveSession(Code{Source: "RETURN_NUM: 1"}, ProgramOptions{})
	if diag != nil {
		t.Fatalf("unexpected diag: %v", diag)
	}
	if ok.vm().Session != nil || getLiveStore(ok.liveID()) == nil {
		t.Fatal("expected live session without SessionState and with registered store")
	}
	ok.Close()
	if getLiveStore(ok.liveID()) != nil {
		t.Fatal("expected Close to unregister the store")
	}
}

func TestEnterWithClockSliceAndHeapRestore(t *testing.T) {
	timeout := uint64(50)
	slice := uint64(5)
	heap := uint64(1 << 30)

	// Wall-clock session: ThreadCPU override installs a temporary CPU meter, removed afterwards.
	wall := startLive(t, ProgramOptions{})
	vm := wall.vm()
	vm.Host.Steps = 77
	var inside *CPUMeter
	var activeInside bool
	diag := wall.EnterWith(Limits{Clock: ClockThreadCPU, TimeoutMs: &timeout}, func(ctx *HostCtx) {
		inside = ctx.vm.CPU
		activeInside = inside != nil && inside.Active
		if ctx.vm.Host.Steps != 0 || ctx.vm.StackBudget != RunStackBudget {
			t.Error("expected steps reset and stack budget set inside EnterWith")
		}
		if ctx.vm.HeapMeter != nil {
			t.Error("expected no heap meter without MaxHeapBytes")
		}
	})
	if diag != nil || inside == nil || !activeInside {
		t.Fatalf("expected temporary active CPU meter: diag=%v", diag)
	}
	if vm.CPU != nil || vm.Host.Steps != 77 {
		t.Fatal("expected CPU meter removed and steps restored after EnterWith")
	}

	// ThreadCPU session with slice and heap limits.
	cpu := startLive(t, ProgramOptions{Limits: &Limits{Clock: ClockThreadCPU, SliceMs: &slice, MaxHeapBytes: &heap}})
	vm = cpu.vm()
	origCPU, origSlice, origHeap := vm.CPU, vm.Slice, vm.HeapMeter
	origCPU.Total = time.Second
	origLimits := vm.Limits

	// ClockWall override disables CPU and slice meters, then restores (and resets) the originals.
	small := uint64(1 << 20)
	diag = cpu.EnterWith(Limits{Clock: ClockWall, MaxHeapBytes: &small}, func(ctx *HostCtx) {
		if ctx.vm.CPU != nil || ctx.vm.Slice != nil {
			t.Error("expected CPU and slice meters disabled for wall clock without SliceMs")
		}
		if ctx.vm.HeapMeter == nil || ctx.vm.HeapMeter.Limit != small || ctx.vm.HeapMeter == origHeap {
			t.Error("expected temporary heap meter")
		}
		if ctx.vm.Limits.Clock != ClockWall {
			t.Error("expected override limits inside")
		}
	})
	if diag != nil {
		t.Fatalf("EnterWith failed: %v", diag)
	}
	if vm.CPU != origCPU || vm.CPU.Total != 0 || vm.Slice != origSlice || vm.HeapMeter != origHeap {
		t.Fatal("expected original CPU (reset), slice, and heap meters restored")
	}
	if vm.Limits.Clock != origLimits.Clock || vm.Limits.SliceMs != origLimits.SliceMs {
		t.Fatal("expected original limits restored")
	}

	// ThreadCPU override keeps the session meter and resets it; SliceMs installs a fresh slice meter.
	origCPU.Total = time.Second
	var sliceInside *SliceMeter
	diag = cpu.EnterWith(Limits{Clock: ClockThreadCPU, SliceMs: &slice}, func(ctx *HostCtx) {
		sliceInside = ctx.vm.Slice
		if ctx.vm.CPU != origCPU {
			t.Error("expected session CPU meter reused")
		}
	})
	if diag != nil || sliceInside == nil || sliceInside == origSlice || sliceInside.StartedAt.IsZero() {
		t.Fatal("expected a fresh started slice meter inside EnterWith")
	}
	if vm.CPU != origCPU || vm.CPU.Total != 0 || vm.Slice == nil {
		t.Fatal("expected CPU reset and slice retained for session with SliceMs")
	}

	// Panic restores limits and meters and marks the session fatal.
	vm.Slice = origSlice
	diag = cpu.EnterWith(Limits{Clock: ClockWall}, func(ctx *HostCtx) {
		ctx.vm.Host.Steps = 999
		panic("boom")
	})
	if diag == nil || diag.Message != "The host panicked during a live session call." || !cpu.IsFatal() {
		t.Fatalf("expected panic diagnostic, got %v", diag)
	}
	if vm.CPU != origCPU || vm.Slice != origSlice || vm.HeapMeter != origHeap || vm.Limits.Clock != ClockThreadCPU || vm.Host.Steps == 999 {
		t.Fatal("expected meters and limits restored after panic")
	}

	// A fatal set by the host before panicking is preserved.
	other := startLive(t, ProgramOptions{})
	custom := &Diagnostic{Kind: DiagnosticMemoryLimit, Message: "custom"}
	if got := other.Enter(func(ctx *HostCtx) { ctx.vm.Fatal = custom; panic("x") }); got != custom {
		t.Fatalf("expected pre-existing fatal to be returned, got %v", got)
	}

	// A fatal set without panicking is surfaced and pending jobs are not drained.
	third := startLive(t, ProgramOptions{})
	ran := false
	got := third.Enter(func(ctx *HostCtx) {
		ctx.vm.PendingJobs = append(ctx.vm.PendingJobs, func(*VM) { ran = true })
		ctx.vm.Fatal = custom
	})
	if got != custom || ran {
		t.Fatal("expected fatal surfaced without draining jobs")
	}
}

func TestEnterValErrors(t *testing.T) {
	sess := startLive(t, ProgramOptions{})
	zero := uint64(0)
	v, diag := EnterValWith(sess, Limits{SliceMs: &zero}, func(*HostCtx) int { return 5 })
	if diag == nil || v != 0 || sess.IsFatal() {
		t.Fatalf("expected invalid limits error with zero value, got %d %v", v, diag)
	}
	v, diag = EnterValWith(sess, Limits{}, func(*HostCtx) int { return 5 })
	if diag != nil || v != 5 {
		t.Fatalf("expected 5, got %d %v", v, diag)
	}
	s, diag := EnterVal(sess, func(*HostCtx) string { panic("die") })
	if diag == nil || s != "" {
		t.Fatal("expected EnterVal panic to return zero and diagnostic")
	}
	s, diag = EnterVal(sess, func(*HostCtx) string { return "never" })
	if diag == nil || s != "" {
		t.Fatal("expected EnterVal on fatal session to return zero and diagnostic")
	}
	v, diag = EnterValWith(sess, Limits{}, func(*HostCtx) int { return 9 })
	if diag == nil || v != 0 {
		t.Fatal("expected EnterValWith on fatal session to return zero and diagnostic")
	}
}

func TestLiveSessionEvalModuleFatalAndCompileError(t *testing.T) {
	sess := startLive(t, ProgramOptions{Metadata: map[string]string{"k": "v"}})
	out := sess.EvalModule("SYNTAX_ERROR: broken", "bad.js")
	if out.Err == nil || out.Err.Kind != DiagnosticParseError || out.Metadata["k"] != "v" {
		t.Fatalf("expected parse error with metadata, got %+v", out)
	}
	if sess.IsFatal() {
		t.Fatal("compile errors must not poison the session")
	}
	out = sess.EvalModule("THROW: rt", "t.js")
	if out.Err == nil || out.Err.Kind != DiagnosticRuntimeError || sess.IsFatal() {
		t.Fatalf("expected runtime error, got %+v", out)
	}

	// Nil runtime compiler falls back to the default compiler.
	sess.program.rt.Compiler = nil
	if out := sess.EvalModule("RETURN_STR: dflt", "d.js"); out.Err != nil || out.Value != "dflt" {
		t.Fatalf("expected default compiler, got %+v", out)
	}
	// Source limit is honored.
	limit := 4
	sess.vm().Limits.MaxSourceBytes = &limit
	if out := sess.EvalModule("RETURN_NUM: 12345", "big.js"); out.Err == nil || !strings.Contains(out.Err.Message, "max_source_bytes") {
		t.Fatalf("expected source limit error, got %+v", out)
	}
	sess.vm().Limits.MaxSourceBytes = nil

	fatal := &Diagnostic{Kind: DiagnosticTimeout, Message: "dead"}
	sess.vm().Fatal = fatal
	compiled := false
	sess.program.rt.Compiler = func(string, string, int) (*CompiledModule, *Diagnostic) {
		compiled = true
		return nil, nil
	}
	out = sess.EvalModule("RETURN_NUM: 1", "x.js")
	if out.Err != fatal || compiled {
		t.Fatalf("expected sticky fatal without compiling, got %+v compiled=%v", out, compiled)
	}
	if out := sess.EvalCompiled(&CompiledModule{Name: "c"}); out.Err != fatal {
		t.Fatal("expected EvalCompiled on fatal session to return fatal")
	}
}

func TestHostCtxRootsOutsideAndDuringMarking(t *testing.T) {
	// Outside a LiveSession, root operations fail safely.
	plain := NewHostCtx(NewVM(Limits{}), nil)
	if _, ok := plain.Root(plain.Object()); ok {
		t.Fatal("expected Root outside LiveSession to fail")
	}
	if _, ok := plain.GetRoot(Root{liveID: 1, slot: 0, generation: 1}); ok {
		t.Fatal("expected GetRoot outside LiveSession to fail")
	}
	plain.Unroot(Root{liveID: 1, slot: 0, generation: 1}) // no-op

	sess := startLive(t, ProgramOptions{})
	other := startLive(t, ProgramOptions{})
	vm := sess.vm()
	ctx := NewHostCtx(vm, nil)

	// Primitive roots round-trip.
	r, ok := ctx.Root(Num(4))
	if !ok {
		t.Fatal("expected primitive Root to succeed")
	}
	if v, ok := ctx.GetRoot(r); !ok || v.v.Num != 4 {
		t.Fatal("expected primitive root to resolve")
	}

	// Foreign and stale roots are rejected; unrooting them is a no-op.
	foreignRoot, _ := NewHostCtx(other.vm(), nil).Root(Num(1))
	if _, ok := ctx.GetRoot(foreignRoot); ok {
		t.Fatal("expected foreign root rejection")
	}
	ctx.Unroot(foreignRoot)
	ctx.Unroot(r)
	if _, ok := ctx.GetRoot(r); ok {
		t.Fatal("expected stale root rejection")
	}
	ctx.Unroot(r)
	if len(vm.Live.free) != 1 {
		t.Fatal("expected stale unroot to be ignored")
	}

	// Slot reuse bumps the generation.
	r2, _ := ctx.Root(Num(5))
	if r2.slot != r.slot || r2.generation != r.generation+1 {
		t.Fatalf("expected slot reuse with generation bump, r=%+v r2=%+v", r, r2)
	}

	// SATB: rooting an unmarked object during incremental marking shades it immediately.
	obj := vm.NewObject()
	vm.GCStart()
	if vm.Heap.Objs[obj].Marked {
		t.Fatal("precondition: unreachable object must be unmarked")
	}
	rObj, ok := ctx.Root(ValOf(ValueObj(obj)))
	if !ok || !vm.Heap.Objs[obj].Marked {
		t.Fatal("expected Root to shade the value during marking")
	}
	for !vm.GCStepOne() {
	}
	if _, ok := ctx.GetRoot(rObj); !ok || vm.Heap.Objs[obj].Freed {
		t.Fatal("expected rooted object to survive the cycle")
	}

	// Freed objects cannot be rooted, and existing roots to them resolve to false.
	vm.Heap.Objs[obj].Freed = true
	if _, ok := ctx.Root(ValOf(ValueObj(obj))); ok {
		t.Fatal("expected Root to reject a doomed value")
	}
	if _, ok := ctx.GetRoot(rObj); ok {
		t.Fatal("expected GetRoot to reject a doomed value")
	}
}

func TestHostCtxDataOutsideLiveSessionAndMissingTypes(t *testing.T) {
	plain := NewHostCtx(NewVM(Limits{}), nil)
	called := false
	plain.SetData(1)
	SetCtxData(plain, 2)
	if plain.WithData(reflect.TypeOf(0), func(any) { called = true }) ||
		plain.WithDataMut(reflect.TypeOf(0), func(*any) { called = true }) {
		t.Fatal("expected WithData/WithDataMut outside LiveSession to fail")
	}
	if v, ok := WithCtxData(plain, func(*int) int { called = true; return 1 }); ok || v != 0 {
		t.Fatal("expected WithCtxData outside LiveSession to fail")
	}
	if v, ok := WithCtxDataMut(plain, func(*int) int { called = true; return 1 }); ok || v != 0 {
		t.Fatal("expected WithCtxDataMut outside LiveSession to fail")
	}
	if called {
		t.Fatal("callbacks must not run outside LiveSession")
	}

	sess := startLive(t, ProgramOptions{})
	type absent struct{ n int }
	type present struct{ n int }
	SetSessionData(sess, present{n: 1})
	sess.Enter(func(ctx *HostCtx) {
		if ctx.WithData(reflect.TypeOf(absent{}), func(any) { called = true }) ||
			ctx.WithDataMut(reflect.TypeOf(absent{}), func(*any) { called = true }) {
			t.Error("expected missing type lookups to fail")
		}
		if _, ok := WithCtxData(ctx, func(*absent) int { called = true; return 0 }); ok {
			t.Error("expected WithCtxData for missing type to fail")
		}
		if _, ok := WithCtxDataMut(ctx, func(*absent) int { called = true; return 0 }); ok {
			t.Error("expected WithCtxDataMut for missing type to fail")
		}
		// Pointer and value types are distinct keys.
		if _, ok := WithCtxData(ctx, func(**present) int { return 0 }); ok {
			t.Error("expected pointer type not to match stored value type")
		}
		n, ok := WithCtxDataMut(ctx, func(p *present) int { p.n = 41; return p.n })
		if !ok || n != 41 {
			t.Error("expected WithCtxDataMut to mutate the stored value")
		}
	})
	if called {
		t.Fatal("callbacks must not run for missing types")
	}
	if _, ok := WithSessionData(sess, func(*absent) int { return 0 }); ok {
		t.Fatal("expected WithSessionData for missing type to fail")
	}
	if _, ok := WithSessionDataMut(sess, func(*absent) int { return 0 }); ok {
		t.Fatal("expected WithSessionDataMut for missing type to fail")
	}
	got, ok := WithSessionData(sess, func(p *present) int { p.n = 1000; return p.n })
	if !ok || got != 1000 {
		t.Fatal("expected WithSessionData to read the stored value")
	}
	if n, _ := WithSessionData(sess, func(p *present) int { return p.n }); n != 41 {
		t.Fatalf("expected read-only borrow not to write back, got %d", n)
	}

	// After Close the data store is gone.
	sess.Close()
	if _, ok := WithSessionData(sess, func(p *present) int { return p.n }); ok {
		t.Fatal("expected data to be unavailable after Close")
	}
}

func TestLocalFnReusesHostFunctionIndex(t *testing.T) {
	sess := startLive(t, ProgramOptions{})
	vm := sess.vm()
	ctx := NewHostCtx(vm, nil)
	fn, err := ctx.LocalFn("first", func(*HostCtx, Args) (Val, error) { return Num(1), nil })
	if err != nil {
		t.Fatalf("LocalFn failed: %v", err)
	}
	if got := ctx.FormatVal(fn); got != "[Function: first]" || ctx.TypeOf(fn) != "function" {
		t.Fatalf("unexpected local fn: %q", got)
	}
	nFns := len(vm.Host.Functions)
	sess.CollectGarbage()
	if len(vm.Live.fnFree) != 1 {
		t.Fatal("expected unreachable local fn to be reclaimed")
	}
	if _, err := ctx.Call(fn, Undefined(), nil); err == nil {
		t.Fatal("expected calling a swept local fn to fail")
	}
	fn2, err := ctx.LocalFn("second", func(*HostCtx, Args) (Val, error) { return Num(2), nil })
	if err != nil {
		t.Fatalf("LocalFn failed: %v", err)
	}
	if len(vm.Host.Functions) != nFns || len(vm.Live.fnFree) != 0 {
		t.Fatal("expected host function index to be reused")
	}
	if res, err := ctx.Call(fn2, Undefined(), nil); err != nil || res.v.Num != 2 {
		t.Fatalf("expected reused entry to dispatch to new closure, got %v %v", res, err)
	}

	// LocalFn registration fails once the backing store has been closed.
	sess.Close()
	if _, err := ctx.LocalFn("gone", func(*HostCtx, Args) (Val, error) { return Undefined(), nil }); err == nil {
		t.Fatal("expected LocalFn to fail after Close")
	}
}
