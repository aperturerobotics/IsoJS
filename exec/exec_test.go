package exec

import (
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// manualFuture is a test Future whose readiness is controlled externally and
// which records poll counts, cancellation, and its latest Waker.
type manualFuture[T any] struct {
	mu       sync.Mutex
	ready    bool
	val      T
	polls    int
	waker    Waker
	canceled bool
	onPoll   func(pollNum int, w Waker)
}

func (m *manualFuture[T]) Poll(cx *Context) Poll[T] {
	// Capture the waker and invoke any hook before reporting readiness.
	m.mu.Lock()
	m.polls++
	pollNum := m.polls
	m.waker = cx.Waker()
	hook := m.onPoll
	ready := m.ready
	val := m.val
	m.mu.Unlock()

	if hook != nil {
		hook(pollNum, cx.Waker())
	}
	if ready {
		return Ready(val)
	}
	return Pending[T]()
}

func (m *manualFuture[T]) Cancel() {
	m.mu.Lock()
	m.canceled = true
	m.mu.Unlock()
}

func (m *manualFuture[T]) complete(val T) {
	// Mark the future ready and notify its registered waker outside the lock.
	m.mu.Lock()
	m.val = val
	m.ready = true
	w := m.waker
	m.mu.Unlock()

	if w != nil {
		w.Wake()
	}
}

func (m *manualFuture[T]) wake() {
	// Snapshot the registered waker and invoke it outside the mutex.
	m.mu.Lock()
	w := m.waker
	m.mu.Unlock()
	if w != nil {
		w.Wake()
	}
}

func (m *manualFuture[T]) pollCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.polls
}

func (m *manualFuture[T]) isCanceled() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.canceled
}

func TestBlockOnNilAndHelpers(t *testing.T) {
	// Verify nil guards on BlockOn, Context, and WakerFunc.
	if val, ok := BlockOn[int](nil); ok || val != 0 {
		t.Fatalf("BlockOn(nil) = (%d, %v), want (0, false)", val, ok)
	}
	var nilCtx *Context
	if nilCtx.Waker() != nil {
		t.Fatalf("(*Context)(nil).Waker() = %v, want nil", nilCtx.Waker())
	}
	var nilWaker WakerFunc
	nilWaker.Wake()
}

func TestBlockOnImmediateAndSelfWake(t *testing.T) {
	// Immediately ready future should complete on the first poll.
	polls := 0
	val, ok := BlockOn(FutureFunc[string](func(cx *Context) Poll[string] {
		polls++
		return Ready("done")
	}))
	if !ok || val != "done" || polls != 1 {
		t.Fatalf("BlockOn immediate = (%q, %v) in %d polls, want (\"done\", true) in 1 poll", val, ok, polls)
	}

	// Self-waking future should not park when it wakes itself before returning Pending.
	polls = 0
	val, ok = BlockOn(FutureFunc[string](func(cx *Context) Poll[string] {
		polls++
		if polls < 3 {
			cx.Waker().Wake()
			return Pending[string]()
		}
		return Ready("woken")
	}))
	if !ok || val != "woken" || polls != 3 {
		t.Fatalf("BlockOn self-wake = (%q, %v) in %d polls, want (\"woken\", true) in 3 polls", val, ok, polls)
	}
}

func TestBlockOnAsyncWakeAndCoalescing(t *testing.T) {
	// Wake from another goroutine multiple times to verify unparking and coalescing.
	registered := make(chan Waker, 1)
	var ready atomic.Bool
	f := FutureFunc[int](func(cx *Context) Poll[int] {
		if ready.Load() {
			return Ready(42)
		}
		select {
		case registered <- cx.Waker():
		default:
		}
		return Pending[int]()
	})

	go func() {
		// Send multiple wakes before flipping ready to verify coalescing.
		w := <-registered
		w.Wake()
		w.Wake()
		time.Sleep(5 * time.Millisecond)
		ready.Store(true)
		w.Wake()
	}()

	val, ok := BlockOn[int](f)
	if !ok || val != 42 {
		t.Fatalf("BlockOn async = (%d, %v), want (42, true)", val, ok)
	}
}

func TestTasksEmptyAndNilSpawn(t *testing.T) {
	// Both zero-value and NewTasks instances start empty and ignore nil futures.
	var zero Tasks[int]
	for _, tasks := range []*Tasks[int]{&zero, NewTasks[int]()} {
		if !tasks.IsEmpty() {
			t.Fatal("new Tasks should be empty")
		}
		if tags := tasks.Tags(); len(tags) != 0 {
			t.Fatalf("Tags() = %v, want empty", tags)
		}
		if tasks.HasReady() {
			t.Fatal("HasReady() = true, want false")
		}
		if done := tasks.PollReady(); len(done) != 0 {
			t.Fatalf("PollReady() = %v, want empty", done)
		}
		if res := tasks.Spawn(1, nil, nil); res.Ready {
			t.Fatalf("Spawn(nil) = %+v, want Pending", res)
		}
		if !tasks.IsEmpty() {
			t.Fatal("Tasks should remain empty after Spawn(nil)")
		}
	}
}

func TestTasksSpawnImmediateAndPending(t *testing.T) {
	// Immediate completion should return Ready without occupying a live slot.
	tasks := NewTasks[string]()
	res := tasks.Spawn(10, FutureFunc[string](func(cx *Context) Poll[string] {
		return Ready("instant")
	}), nil)
	if !res.Ready || res.Value != "instant" {
		t.Fatalf("Spawn immediate = %+v, want Ready(\"instant\")", res)
	}
	if !tasks.IsEmpty() {
		t.Fatal("Tasks should be empty after immediate completion")
	}

	// Pending futures should be polled once on Spawn and tracked in Tags.
	f1 := &manualFuture[string]{}
	f2 := &manualFuture[string]{}
	if r := tasks.Spawn(1, f1, nil); r.Ready {
		t.Fatalf("Spawn(f1) = %+v, want Pending", r)
	}
	if r := tasks.Spawn(2, f2, nil); r.Ready {
		t.Fatalf("Spawn(f2) = %+v, want Pending", r)
	}
	if tasks.IsEmpty() {
		t.Fatal("Tasks should not be empty")
	}
	if f1.pollCount() != 1 || f2.pollCount() != 1 {
		t.Fatalf("initial poll counts = (%d, %d), want (1, 1)", f1.pollCount(), f2.pollCount())
	}

	tags := tasks.Tags()
	slices.Sort(tags)
	if !slices.Equal(tags, []uint32{1, 2}) {
		t.Fatalf("Tags() = %v, want [1 2]", tags)
	}

	// Only woken tasks are polled, and duplicate wakes before PollReady coalesce.
	f2.wake()
	f2.wake()
	f2.wake()
	if !tasks.HasReady() {
		t.Fatal("HasReady() = false after wake, want true")
	}
	if done := tasks.PollReady(); len(done) != 0 {
		t.Fatalf("PollReady() while pending = %v, want empty", done)
	}
	if f1.pollCount() != 1 || f2.pollCount() != 2 {
		t.Fatalf("poll counts after waking only f2 = (%d, %d), want (1, 2)", f1.pollCount(), f2.pollCount())
	}

	// Complete f2 then f1 and verify completion order.
	f2.complete("two")
	f1.complete("one")
	done := tasks.PollReady()
	want := []Completed[string]{{Tag: 2, Value: "two"}, {Tag: 1, Value: "one"}}
	if !slices.Equal(done, want) {
		t.Fatalf("PollReady() = %+v, want %+v", done, want)
	}
	if !tasks.IsEmpty() {
		t.Fatal("Tasks should be empty after all tasks complete")
	}
}

func TestTasksSpawnWithHome(t *testing.T) {
	// Home.Run executes the initial poll when active and cancels when shut down.
	tasks := NewTasks[int]()
	homeCalls := 0
	activeHome := HomeFunc(func(fn func()) bool {
		homeCalls++
		fn()
		return true
	})

	res := tasks.Spawn(7, FutureFunc[int](func(cx *Context) Poll[int] {
		return Ready(77)
	}), activeHome)
	if !res.Ready || res.Value != 77 || homeCalls != 1 {
		t.Fatalf("Spawn with active Home = (%+v, calls=%d), want (Ready(77), 1)", res, homeCalls)
	}

	// Rejected Home.Run must not store the task and must cancel it.
	dropped := &manualFuture[int]{}
	closedHome := HomeFunc(func(fn func()) bool {
		return false
	})
	res = tasks.Spawn(8, dropped, closedHome)
	if res.Ready {
		t.Fatalf("Spawn with closed Home = %+v, want Pending", res)
	}
	if !tasks.IsEmpty() {
		t.Fatal("Tasks should remain empty when Home.Run returns false")
	}
	if dropped.pollCount() != 0 {
		t.Fatalf("dropped future pollCount = %d, want 0", dropped.pollCount())
	}
	if !dropped.isCanceled() {
		t.Fatal("dropped future should be canceled when Home.Run returns false")
	}
}

func TestTasksSlotReuseAndStaleWaker(t *testing.T) {
	// A stale waker from a finished task must not spuriously poll a new task in the same slot.
	tasks := NewTasks[int]()
	first := &manualFuture[int]{}
	tasks.Spawn(1, first, nil)
	first.complete(100)
	if done := tasks.PollReady(); len(done) != 1 || done[0].Value != 100 {
		t.Fatalf("first completion = %+v, want [{Tag:1 Value:100}]", done)
	}

	second := &manualFuture[int]{}
	tasks.Spawn(2, second, nil)
	if len(tasks.slots) != 1 {
		t.Fatalf("expected slot reuse (len=%d), want 1", len(tasks.slots))
	}

	// Fire the stale waker from the first task.
	first.wake()
	if done := tasks.PollReady(); len(done) != 0 {
		t.Fatalf("unexpected completions from stale wake: %+v", done)
	}
	if second.pollCount() != 1 {
		t.Fatalf("second task polled %d times after stale wake, want 1", second.pollCount())
	}
}

func TestTasksSelfWakeDuringPollReady(t *testing.T) {
	// A task that wakes itself while being polled must remain queued for the next PollReady.
	tasks := NewTasks[int]()
	var f *manualFuture[int]
	f = &manualFuture[int]{
		onPoll: func(pollNum int, w Waker) {
			if pollNum == 2 {
				w.Wake()
			}
		},
	}
	tasks.Spawn(5, f, nil)
	f.wake()

	if done := tasks.PollReady(); len(done) != 0 {
		t.Fatalf("first PollReady = %+v, want empty", done)
	}
	if !tasks.HasReady() {
		t.Fatal("HasReady() = false after self-wake during PollReady, want true")
	}
	if done := tasks.PollReady(); len(done) != 0 {
		t.Fatalf("second PollReady = %+v, want empty", done)
	}
	if f.pollCount() != 3 {
		t.Fatalf("pollCount = %d, want 3", f.pollCount())
	}
}

func TestTasksParentWakerAndSetParent(t *testing.T) {
	// ParentWaker must track SetParent updates and invoke parents outside the lock.
	tasks := NewTasks[int]()
	pw := tasks.ParentWaker()

	// Waking with no parent installed is a safe no-op.
	pw.Wake()

	var countA, countB atomic.Int32
	tasks.SetParent(WakerFunc(func() {
		// Re-entering HasReady inside the parent waker verifies no lock is held.
		_ = tasks.HasReady()
		countA.Add(1)
	}))

	f := &manualFuture[int]{}
	tasks.Spawn(1, f, nil)
	f.wake()
	pw.Wake()
	if countA.Load() != 2 {
		t.Fatalf("parent A wakes = %d, want 2", countA.Load())
	}

	// Swap parent and verify the previously created ParentWaker notifies the new parent.
	tasks.SetParent(WakerFunc(func() {
		countB.Add(1)
	}))
	pw.Wake()
	f.wake()
	if countA.Load() != 2 || countB.Load() != 2 {
		t.Fatalf("parent wakes = (A:%d, B:%d), want (2, 2)", countA.Load(), countB.Load())
	}

	// Clearing parent stops notifications.
	tasks.SetParent(nil)
	pw.Wake()
	f.wake()
	if countB.Load() != 2 {
		t.Fatalf("parent B wakes after nil = %d, want 2", countB.Load())
	}
}

func TestTasksClearCancelsAndResets(t *testing.T) {
	// Clear cancels live futures, empties slots, and discards queued wakes.
	tasks := NewTasks[int]()
	f1 := &manualFuture[int]{}
	f2 := &manualFuture[int]{}
	tasks.Spawn(1, f1, nil)
	tasks.Spawn(2, f2, nil)
	f1.wake()
	if !tasks.HasReady() {
		t.Fatal("expected HasReady() == true before Clear")
	}

	tasks.Clear()
	if !tasks.IsEmpty() {
		t.Fatal("IsEmpty() = false after Clear")
	}
	if tasks.HasReady() {
		t.Fatal("HasReady() = true after Clear")
	}
	if !f1.isCanceled() || !f2.isCanceled() {
		t.Fatalf("canceled = (%v, %v), want (true, true)", f1.isCanceled(), f2.isCanceled())
	}
	if done := tasks.PollReady(); len(done) != 0 {
		t.Fatalf("PollReady() after Clear = %+v, want empty", done)
	}
}

func TestWakeAtOrderingAndReentrant(t *testing.T) {
	// Nil waker should be safely ignored.
	WakeAt(time.Now(), nil)

	// Past deadline should wake promptly.
	pastCh := make(chan struct{}, 1)
	WakeAt(time.Now().Add(-10*time.Millisecond), WakerFunc(func() {
		pastCh <- struct{}{}
	}))
	select {
	case <-pastCh:
	case <-time.After(time.Second):
		t.Fatal("past deadline did not wake")
	}

	// Earlier deadline scheduled after a later deadline must wake first.
	order := make(chan string, 2)
	now := time.Now()
	laterAt := now.Add(60 * time.Millisecond)
	earlierAt := now.Add(15 * time.Millisecond)

	WakeAt(laterAt, WakerFunc(func() {
		order <- "later"
	}))
	WakeAt(earlierAt, WakerFunc(func() {
		order <- "earlier"
	}))

	first := <-order
	firstTime := time.Now()
	second := <-order
	if first != "earlier" || second != "later" {
		t.Fatalf("wake order = (%s, %s), want (earlier, later)", first, second)
	}
	if firstTime.Before(earlierAt) {
		t.Fatalf("earlier deadline woke prematurely by %v", earlierAt.Sub(firstTime))
	}

	// Re-entrant WakeAt from inside a waker callback must not deadlock.
	reentrantDone := make(chan struct{}, 1)
	WakeAt(time.Now().Add(5*time.Millisecond), WakerFunc(func() {
		WakeAt(time.Now().Add(5*time.Millisecond), WakerFunc(func() {
			reentrantDone <- struct{}{}
		}))
	}))
	select {
	case <-reentrantDone:
	case <-time.After(time.Second):
		t.Fatal("re-entrant WakeAt deadlocked or timed out")
	}
}

func TestBlockOnWithTasksAndWakeAt(t *testing.T) {
	// Drive a Tasks set to completion via BlockOn and WakeAt.
	tasks := NewTasks[string]()
	const taskTag uint32 = 99
	deadline := time.Now().Add(15 * time.Millisecond)
	var scheduled bool

	tasks.Spawn(taskTag, FutureFunc[string](func(cx *Context) Poll[string] {
		if !time.Now().Before(deadline) {
			return Ready("timer-done")
		}
		if !scheduled {
			scheduled = true
			WakeAt(deadline, cx.Waker())
		}
		return Pending[string]()
	}), nil)

	driver := FutureFunc[string](func(cx *Context) Poll[string] {
		tasks.SetParent(cx.Waker())
		for _, done := range tasks.PollReady() {
			if done.Tag == taskTag {
				return Ready(done.Value)
			}
		}
		return Pending[string]()
	})

	val, ok := BlockOn[string](driver)
	if !ok || val != "timer-done" {
		t.Fatalf("integrated BlockOn = (%q, %v), want (\"timer-done\", true)", val, ok)
	}
	if !tasks.IsEmpty() {
		t.Fatal("Tasks should be empty after completion")
	}
}

func TestBlockOnDoubleWakeCoalesces(t *testing.T) {
	// Two synchronous wakes before Pending must coalesce into one buffered signal
	// without blocking the poller.
	polls := 0
	val, ok := BlockOn(FutureFunc[int](func(cx *Context) Poll[int] {
		polls++
		if polls == 1 {
			cx.Waker().Wake()
			cx.Waker().Wake()
			return Pending[int]()
		}
		return Ready(7)
	}))
	if !ok || val != 7 || polls != 2 {
		t.Fatalf("BlockOn double wake = (%d, %v) in %d polls, want (7, true) in 2 polls", val, ok, polls)
	}
}

func TestTasksTagsSkipsHoles(t *testing.T) {
	// Completing a middle task leaves a nil hole that Tags must skip.
	tasks := NewTasks[int]()
	fs := []*manualFuture[int]{{}, {}, {}}
	for i, f := range fs {
		tasks.Spawn(uint32(i+1), f, nil)
	}
	fs[1].complete(2)
	if done := tasks.PollReady(); len(done) != 1 || done[0].Tag != 2 {
		t.Fatalf("PollReady() = %+v, want [{Tag:2 Value:2}]", done)
	}
	if tasks.slots[1] != nil {
		t.Fatal("expected nil hole at slot 1")
	}

	tags := tasks.Tags()
	slices.Sort(tags)
	if !slices.Equal(tags, []uint32{1, 3}) {
		t.Fatalf("Tags() = %v, want [1 3]", tags)
	}
}

func TestTasksSpawnWithHomePending(t *testing.T) {
	// An active Home that runs a Pending future stores it as a live task.
	tasks := NewTasks[int]()
	homeCalls := 0
	home := HomeFunc(func(fn func()) bool {
		homeCalls++
		fn()
		return true
	})
	f := &manualFuture[int]{}
	if res := tasks.Spawn(3, f, home); res.Ready {
		t.Fatalf("Spawn pending via Home = %+v, want Pending", res)
	}
	if homeCalls != 1 || f.pollCount() != 1 {
		t.Fatalf("home calls = %d, polls = %d, want (1, 1)", homeCalls, f.pollCount())
	}
	if tasks.IsEmpty() || !slices.Equal(tasks.Tags(), []uint32{3}) {
		t.Fatalf("Tags() = %v, want [3]", tasks.Tags())
	}
	if f.isCanceled() {
		t.Fatal("future spawned via active Home must not be canceled")
	}

	// Completion is delivered through PollReady.
	f.complete(33)
	done := tasks.PollReady()
	if !slices.Equal(done, []Completed[int]{{Tag: 3, Value: 33}}) {
		t.Fatalf("PollReady() = %+v, want [{Tag:3 Value:33}]", done)
	}
	if !tasks.IsEmpty() {
		t.Fatal("Tasks should be empty after completion")
	}
}

func TestTasksHasReadyClearedByPollReady(t *testing.T) {
	// PollReady drains the ready queue even if the task stays pending.
	tasks := NewTasks[int]()
	f := &manualFuture[int]{}
	tasks.Spawn(1, f, nil)
	f.wake()
	if !tasks.HasReady() {
		t.Fatal("HasReady() = false after wake, want true")
	}
	tasks.PollReady()
	if tasks.HasReady() {
		t.Fatal("HasReady() = true after PollReady, want false")
	}

	// A wake after draining is queued again rather than deduplicated away.
	f.wake()
	if !tasks.HasReady() {
		t.Fatal("HasReady() = false after second wake, want true")
	}
	if tasks.PollReady(); f.pollCount() != 3 {
		t.Fatalf("pollCount = %d, want 3", f.pollCount())
	}
}

func TestTasksStaleWakerOnNilSlot(t *testing.T) {
	// A stale waker firing on a freed, not-yet-reused slot is ignored.
	tasks := NewTasks[int]()
	keep := &manualFuture[int]{}
	gone := &manualFuture[int]{}
	tasks.Spawn(1, keep, nil)
	tasks.Spawn(2, gone, nil)
	gone.complete(2)
	if done := tasks.PollReady(); len(done) != 1 || done[0].Tag != 2 {
		t.Fatalf("PollReady() = %+v, want [{Tag:2 Value:2}]", done)
	}

	gone.wake()
	if !tasks.HasReady() {
		t.Fatal("HasReady() = false after stale wake, want true")
	}
	if done := tasks.PollReady(); len(done) != 0 {
		t.Fatalf("PollReady() after stale wake = %+v, want empty", done)
	}
	if gone.pollCount() != 2 || keep.pollCount() != 1 {
		t.Fatalf("poll counts = (gone:%d, keep:%d), want (2, 1)", gone.pollCount(), keep.pollCount())
	}
}

func TestTasksStaleWakerAfterClear(t *testing.T) {
	// A waker from before Clear points past the now-empty slot slice.
	tasks := NewTasks[int]()
	old := &manualFuture[int]{}
	tasks.Spawn(1, old, nil)
	tasks.Clear()
	if len(tasks.slots) != 0 {
		t.Fatalf("len(slots) = %d after Clear, want 0", len(tasks.slots))
	}
	old.wake()
	if done := tasks.PollReady(); len(done) != 0 {
		t.Fatalf("PollReady() after stale wake on cleared set = %+v, want empty", done)
	}
	if old.pollCount() != 1 {
		t.Fatalf("old pollCount = %d, want 1", old.pollCount())
	}

	// After re-spawning into index 0, the old waker's generation no longer matches.
	fresh := &manualFuture[int]{}
	tasks.Spawn(2, fresh, nil)
	if len(tasks.slots) != 1 {
		t.Fatalf("len(slots) = %d after re-spawn, want 1", len(tasks.slots))
	}
	old.wake()
	if done := tasks.PollReady(); len(done) != 0 {
		t.Fatalf("PollReady() after stale wake on reused slot = %+v, want empty", done)
	}
	if fresh.pollCount() != 1 || old.pollCount() != 1 {
		t.Fatalf("poll counts = (fresh:%d, old:%d), want (1, 1)", fresh.pollCount(), old.pollCount())
	}

	// The fresh task's own waker still works.
	fresh.complete(20)
	if done := tasks.PollReady(); !slices.Equal(done, []Completed[int]{{Tag: 2, Value: 20}}) {
		t.Fatalf("PollReady() = %+v, want [{Tag:2 Value:20}]", done)
	}
}

func TestTasksClearMixedSlotsKeepsParent(t *testing.T) {
	// Clear cancels only live tasks, skips holes, and leaves the parent installed.
	tasks := NewTasks[int]()
	var parentWakes atomic.Int32
	tasks.SetParent(WakerFunc(func() { parentWakes.Add(1) }))

	finished := &manualFuture[int]{}
	live := &manualFuture[int]{}
	tasks.Spawn(1, finished, nil)
	tasks.Spawn(2, live, nil)
	finished.complete(1)
	tasks.PollReady()
	if tasks.slots[0] != nil || tasks.slots[1] == nil {
		t.Fatal("expected mixed nil and non-nil slots before Clear")
	}

	tasks.Clear()
	if finished.isCanceled() {
		t.Fatal("completed task must not be canceled by Clear")
	}
	if !live.isCanceled() {
		t.Fatal("live task must be canceled by Clear")
	}
	if !tasks.IsEmpty() || tasks.Tags() != nil {
		t.Fatalf("after Clear: IsEmpty=%v Tags=%v, want true/nil", tasks.IsEmpty(), tasks.Tags())
	}

	// The parent waker installed before Clear still receives task wakes.
	before := parentWakes.Load()
	next := &manualFuture[int]{}
	tasks.Spawn(3, next, nil)
	next.wake()
	if got := parentWakes.Load(); got != before+1 {
		t.Fatalf("parent wakes after Clear = %d, want %d", got, before+1)
	}
	tasks.ParentWaker().Wake()
	if got := parentWakes.Load(); got != before+2 {
		t.Fatalf("ParentWaker wakes after Clear = %d, want %d", got, before+2)
	}
}

func TestWakeAtMultipleDueDeadlines(t *testing.T) {
	// Several past deadlines and several identical future deadlines must all fire.
	const n = 4
	var wg sync.WaitGroup
	wg.Add(2 * n)
	past := time.Now().Add(-5 * time.Millisecond)
	same := time.Now().Add(10 * time.Millisecond)
	for range n {
		WakeAt(past, WakerFunc(wg.Done))
		WakeAt(same, WakerFunc(wg.Done))
	}

	allDone := make(chan struct{})
	go func() {
		wg.Wait()
		close(allDone)
	}()
	select {
	case <-allDone:
	case <-time.After(2 * time.Second):
		t.Fatal("not all past/simultaneous deadlines fired")
	}
	if time.Now().Before(same) {
		t.Fatal("simultaneous future deadlines fired before their deadline")
	}
}

func TestWakeAtAccurateAfterSlowWaker(t *testing.T) {
	// A slow waker that outlives the next deadline must not delay that deadline
	// by a wait computed before the slow waker ran.
	const (
		firstIn  = 10 * time.Millisecond
		gap      = 100 * time.Millisecond
		busyFor  = 150 * time.Millisecond
		maxDelay = 60 * time.Millisecond
	)
	start := time.Now()
	firstAt := start.Add(firstIn)
	secondAt := firstAt.Add(gap)

	slowDone := make(chan time.Time, 1)
	secondFired := make(chan time.Time, 1)
	WakeAt(firstAt, WakerFunc(func() {
		time.Sleep(busyFor)
		slowDone <- time.Now()
	}))
	WakeAt(secondAt, WakerFunc(func() {
		secondFired <- time.Now()
	}))

	var finishedAt, firedAt time.Time
	select {
	case finishedAt = <-slowDone:
	case <-time.After(2 * time.Second):
		t.Fatal("slow waker never ran")
	}
	select {
	case firedAt = <-secondFired:
	case <-time.After(2 * time.Second):
		t.Fatal("second deadline never fired")
	}
	if firedAt.Before(secondAt) {
		t.Fatalf("second deadline fired %v early", secondAt.Sub(firedAt))
	}
	if delay := firedAt.Sub(finishedAt); delay > maxDelay {
		t.Fatalf("second deadline fired %v after slow waker finished, want <= %v", delay, maxDelay)
	}
}

func TestTasksSlotReuseAfterImmediateAndRejectedSpawn(t *testing.T) {
	// Immediate completions and rejected Home.Run calls must return their slot to the free list.
	tasks := NewTasks[int]()
	closedHome := HomeFunc(func(fn func()) bool { return false })

	for i := range 5 {
		res := tasks.Spawn(uint32(i), FutureFunc[int](func(cx *Context) Poll[int] {
			return Ready(i)
		}), nil)
		if !res.Ready || res.Value != i {
			t.Fatalf("immediate Spawn(%d) = %+v, want Ready(%d)", i, res, i)
		}
		dropped := &manualFuture[int]{}
		if r := tasks.Spawn(uint32(i), dropped, closedHome); r.Ready {
			t.Fatalf("rejected Spawn(%d) = %+v, want Pending", i, r)
		}
		if !dropped.isCanceled() {
			t.Fatalf("rejected Spawn(%d) did not cancel future", i)
		}
	}

	live := &manualFuture[int]{}
	if res := tasks.Spawn(42, live, nil); res.Ready {
		t.Fatalf("live Spawn = %+v, want Pending", res)
	}
	if len(tasks.slots) != 1 {
		t.Fatalf("len(slots) = %d after immediate/rejected spawns, want 1", len(tasks.slots))
	}
}
