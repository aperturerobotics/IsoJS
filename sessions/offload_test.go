package sessions

import (
	"sync/atomic"
	"testing"
	"time"
)

type stepFuture struct {
	polls     int
	readyAt   int
	result    any
	canceled  atomic.Bool
	wakeCount atomic.Int32
}

func (f *stepFuture) Poll(wake func()) (any, bool) {
	f.polls++
	if f.polls >= f.readyAt {
		return f.result, true
	}
	if wake != nil {
		f.wakeCount.Add(1)
		go func() {
			time.Sleep(time.Millisecond)
			wake()
		}()
	}
	return nil, false
}

func (f *stepFuture) Cancel() {
	f.canceled.Store(true)
}

func TestGetHome(t *testing.T) {
	if GetHome(nil) != nil {
		t.Fatal("expected nil Home for nil Offload")
	}
	h := &Home{}
	o := &Offload{Home: h}
	if GetHome(o) != h {
		t.Fatal("expected GetHome to return installed Home")
	}
}

func TestWorkerComputeRunAndBlockOn(t *testing.T) {
	w, err := Spawn()
	if err != nil {
		t.Fatalf("Spawn failed: %v", err)
	}
	defer w.Close()

	// Configure a VM compute stretch that calls both Home.Run and Home.BlockOn.
	vm := NewVM(Limits{Clock: ClockThreadCPU})
	var runResult int
	var awaitResult string
	var sawHome bool
	vm.OnContinue = func(v *VM) {
		h := GetHome(v.Host.Offload)
		sawHome = h != nil
		if res, ok := RunOnHome(h, func() int { return 42 }); ok {
			runResult = res
		}
		fut := &stepFuture{readyAt: 2, result: "async-ok"}
		if res, ok := h.BlockOn(fut); ok {
			awaitResult = res.(string)
		}
	}
	var drove bool
	vm.OnDrive = func(_ *VM) { drove = true }

	// Submit the run and cooperatively poll until it returns.
	w.Compute(&Running{VM: vm})
	wakeCh := make(chan struct{}, 4)
	wake := func() {
		select {
		case wakeCh <- struct{}{}:
		default:
		}
	}
	var back *Running
	deadline := time.After(2 * time.Second)
	for {
		if r, ready := w.Poll(wake); ready {
			back = r
			break
		}
		select {
		case <-wakeCh:
		case <-deadline:
			t.Fatal("timed out waiting for Worker.Poll")
		}
	}

	// Verify host callbacks ran, compute finished, and Home was cleared on return.
	if back == nil || back.VM != vm {
		t.Fatal("expected original Running back from Poll")
	}
	if !sawHome || !drove {
		t.Fatalf("expected sawHome=true, drove=true; got %v, %v", sawHome, drove)
	}
	if runResult != 42 || awaitResult != "async-ok" {
		t.Fatalf("unexpected results: run=%d await=%q", runResult, awaitResult)
	}
	if GetHome(vm.Host.Offload) != nil {
		t.Fatal("expected Home to be cleared after compute stretch")
	}
}

func TestWorkerPanicPropagatesInPoll(t *testing.T) {
	w, err := Spawn()
	if err != nil {
		t.Fatalf("Spawn failed: %v", err)
	}
	defer w.Close()

	// Trigger a panic inside the worker compute stretch and verify Poll re-panics.
	vm := NewVM(Limits{})
	vm.OnContinue = func(_ *VM) { panic("boom-on-worker") }
	w.Compute(&Running{VM: vm})

	wakeCh := make(chan struct{}, 4)
	wake := func() {
		select {
		case wakeCh <- struct{}{}:
		default:
		}
	}

	var recovered any
	func() {
		defer func() { recovered = recover() }()
		deadline := time.After(2 * time.Second)
		for {
			if _, ready := w.Poll(wake); ready {
				return
			}
			select {
			case <-wakeCh:
			case <-deadline:
				t.Fatal("timed out waiting for panic propagation")
			}
		}
	}()
	if recovered != "boom-on-worker" {
		t.Fatalf("expected panic %q, got %v", "boom-on-worker", recovered)
	}
}

func TestWorkerReclaimCancelsPendingAndSkipsJobs(t *testing.T) {
	w, err := Spawn()
	if err != nil {
		t.Fatalf("Spawn failed: %v", err)
	}
	defer w.Close()

	// Start a run that awaits a never-ready future, then reclaim it cleanly.
	neverReady := &stepFuture{readyAt: 999999}
	var blockOnOk atomic.Bool
	var jobRan atomic.Bool
	vm := NewVM(Limits{})
	vm.OnContinue = func(v *VM) {
		h := GetHome(v.Host.Offload)
		_, ok := h.BlockOn(neverReady)
		blockOnOk.Store(ok)
		h.Run(func() any {
			jobRan.Store(true)
			return nil
		})
	}
	w.Compute(&Running{VM: vm})

	// Poll once to install the pending future, then Reclaim.
	time.Sleep(10 * time.Millisecond)
	_, _ = w.Poll(func() {})
	back := w.Reclaim()
	if back == nil || back.VM != vm {
		t.Fatal("expected Reclaim to return the Running VM")
	}
	if !neverReady.canceled.Load() {
		t.Fatal("expected pending future to be canceled by Reclaim")
	}
	if blockOnOk.Load() {
		t.Fatal("expected BlockOn to return false when reclaimed")
	}
	if jobRan.Load() {
		t.Fatal("expected queued host job not to run during Reclaim")
	}
}

// waitForQueued polls the home queue until a message of kind is queued or the deadline passes.
func waitForQueued(t *testing.T, q *homeQueue, kind toHomeKind) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		q.mu.Lock()
		found := false
		for _, m := range q.items {
			if m.kind == kind {
				found = true
				break
			}
		}
		q.mu.Unlock()
		if found {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for queued message kind %d", kind)
}

// closeWithin runs w.Close and fails the test if it does not return before the timeout.
func closeWithin(t *testing.T, w *Worker, d time.Duration) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		w.Close()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatal("Worker.Close deadlocked")
	}
}

func TestHomeQueuePopZeroesSlotsAndResets(t *testing.T) {
	q := newHomeQueue()
	r1, r2 := &Running{}, &Running{}
	if !q.send(toHomeMsg{kind: toHomeBack, run: r1}) || !q.send(toHomeMsg{kind: toHomeBack, run: r2}) {
		t.Fatal("expected sends on open queue to succeed")
	}
	backing := q.items[:cap(q.items)]

	// tryRecv pops in FIFO order and clears the popped slot in the backing array.
	msg, ok, closed := q.tryRecv()
	if !ok || closed || msg.run != r1 {
		t.Fatalf("unexpected tryRecv: ok=%v closed=%v run=%p", ok, closed, msg.run)
	}
	if backing[0].run != nil || backing[0].kind != 0 {
		t.Fatal("expected tryRecv to zero the popped slot")
	}
	if len(q.items)-q.head != 1 {
		t.Fatalf("expected 1 remaining item, got %d", len(q.items)-q.head)
	}

	// recv pops the last item, clears it, and resets head while preserving capacity.
	msg, ok = q.recv()
	if !ok || msg.run != r2 {
		t.Fatalf("unexpected recv: ok=%v run=%p", ok, msg.run)
	}
	if backing[1].run != nil {
		t.Fatal("expected recv to zero the popped slot")
	}
	if len(q.items) != 0 || q.head != 0 || cap(q.items) != cap(backing) {
		t.Fatalf("expected empty reset queue preserving capacity, got len=%d head=%d cap=%d wantCap=%d", len(q.items), q.head, cap(q.items), cap(backing))
	}

	// Empty open queue reports neither a message nor closed.
	if _, ok, closed := q.tryRecv(); ok || closed {
		t.Fatalf("expected empty open queue, got ok=%v closed=%v", ok, closed)
	}

	// Sustained non-empty traffic past homeQueueCompactThreshold compacts head back to 0.
	for i := 0; i < homeQueueCompactThreshold+2; i++ {
		q.send(toHomeMsg{kind: toHomeBack, run: &Running{}})
	}
	for i := 0; i < homeQueueCompactThreshold; i++ {
		if _, ok, _ := q.tryRecv(); !ok {
			t.Fatalf("expected item %d before compaction", i)
		}
	}
	if q.head != 0 || len(q.items) != 2 {
		t.Fatalf("expected compaction to reset head=0 with 2 remaining, got head=%d len=%d", q.head, len(q.items))
	}
}

func TestHomeQueueRecvBlocksUntilSend(t *testing.T) {
	q := newHomeQueue()
	r := &Running{}
	got := make(chan *Running, 1)
	go func() {
		msg, ok := q.recv()
		if !ok {
			got <- nil
			return
		}
		got <- msg.run
	}()
	time.Sleep(5 * time.Millisecond)
	q.send(toHomeMsg{kind: toHomeBack, run: r})
	select {
	case back := <-got:
		if back != r {
			t.Fatal("expected recv to return the sent message")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("recv did not unblock after send")
	}
}

func TestHomeQueueCloseDrainsAndCancels(t *testing.T) {
	q := newHomeQueue()
	var jobCanceled, jobRan atomic.Int32
	fut := &stepFuture{readyAt: 1 << 30}
	var woke atomic.Int32
	q.setWaker(func() { woke.Add(1) })
	q.send(toHomeMsg{kind: toHomeJob, job: func() { jobRan.Add(1) }, cancel: func() { jobCanceled.Add(1) }})
	// Waker is consumed by the first send; re-register it so close must invoke it.
	if woke.Load() != 1 {
		t.Fatalf("expected send to invoke waker once, got %d", woke.Load())
	}
	q.setWaker(func() { woke.Add(1) })
	q.send(toHomeMsg{kind: toHomeAwait, future: fut})
	q.setWaker(func() { woke.Add(10) })
	q.send(toHomeMsg{kind: toHomeJob})   // nil cancel must not panic
	q.send(toHomeMsg{kind: toHomeAwait}) // nil future must not panic
	q.send(toHomeMsg{kind: toHomeBack, run: &Running{}})
	q.setWaker(func() { woke.Add(100) })

	q.close()
	if jobCanceled.Load() != 1 || jobRan.Load() != 0 {
		t.Fatalf("expected drained job canceled and not run: canceled=%d ran=%d", jobCanceled.Load(), jobRan.Load())
	}
	if !fut.canceled.Load() {
		t.Fatal("expected drained await future to be canceled")
	}
	if woke.Load() != 1+1+10+100 {
		t.Fatalf("expected close to invoke the registered waker, got %d", woke.Load())
	}
	q.mu.Lock()
	items, wake := q.items, q.wake
	q.mu.Unlock()
	if items != nil || wake != nil {
		t.Fatal("expected close to clear queued items and waker")
	}

	// A closed queue rejects sends and reports closed to receivers.
	if q.send(toHomeMsg{kind: toHomeBack}) {
		t.Fatal("expected send on closed queue to fail")
	}
	if _, ok, closed := q.tryRecv(); ok || !closed {
		t.Fatalf("expected closed tryRecv, got ok=%v closed=%v", ok, closed)
	}
	if _, ok := q.recv(); ok {
		t.Fatal("expected recv on closed queue to return false")
	}
	q.close() // closing twice is harmless and has no waker to invoke
}

func TestHomeRunAndBlockOnAfterQueueClose(t *testing.T) {
	h := &Home{queue: newHomeQueue()}
	h.queue.close()

	if v, ok := h.Run(func() any { t.Error("job must not run after close"); return 1 }); ok || v != nil {
		t.Fatalf("expected (nil, false) from Run after close, got (%v, %v)", v, ok)
	}
	if v, ok := RunOnHome(h, func() int { t.Error("job must not run after close"); return 7 }); ok || v != 0 {
		t.Fatalf("expected (0, false) from RunOnHome after close, got (%v, %v)", v, ok)
	}
	if v, ok := RunOnHome(h, func() string { return "x" }); ok || v != "" {
		t.Fatalf("expected zero string from RunOnHome after close, got (%q, %v)", v, ok)
	}
	fut := &stepFuture{readyAt: 1}
	if v, ok := h.BlockOn(fut); ok || v != nil {
		t.Fatalf("expected (nil, false) from BlockOn after close, got (%v, %v)", v, ok)
	}
	if !fut.canceled.Load() {
		t.Fatal("expected BlockOn to cancel the future when the queue is closed")
	}
	if fut.polls != 0 {
		t.Fatal("expected future not to be polled after close")
	}
}

func TestHomeRunJobPanicUnblocksWorker(t *testing.T) {
	// If a job panics on the driving goroutine and is recovered, the waiting worker must still unblock.
	h := &Home{queue: newHomeQueue()}
	done := make(chan bool, 1)
	go func() {
		v, ok := h.Run(func() any { panic("host boom") })
		done <- (!ok && v == nil)
	}()
	msg, ok := h.queue.recv()
	if !ok || msg.kind != toHomeJob {
		t.Fatalf("expected queued job, got kind=%v ok=%v", msg.kind, ok)
	}

	// Run the panicking job under recover and verify Home.Run unblocks with (nil, false).
	panicked := false
	func() {
		defer func() {
			if recover() != nil {
				panicked = true
			}
		}()
		msg.job()
	}()
	if !panicked {
		t.Fatal("expected job to panic")
	}
	if !<-done {
		t.Fatal("expected Home.Run to unblock with (nil, false) after job panic")
	}
}

func TestHomeRunDeliversNilResult(t *testing.T) {
	// A job returning nil must still be reported as received (ok == true).
	h := &Home{queue: newHomeQueue()}
	done := make(chan bool, 1)
	go func() {
		v, ok := h.Run(func() any { return nil })
		done <- ok && v == nil
	}()
	msg, ok := h.queue.recv()
	if !ok || msg.kind != toHomeJob || msg.cancel == nil {
		t.Fatalf("expected queued job with cancel hook, got %+v ok=%v", msg.kind, ok)
	}
	msg.job()
	msg.cancel() // cancel after completion must be a no-op (no double close)
	if !<-done {
		t.Fatal("expected Run to return (nil, true)")
	}
}

func TestAwaitAdapterPollAndCancel(t *testing.T) {
	// Pending inner future leaves the reply open; ready inner forwards exactly once.
	inner := &stepFuture{readyAt: 2, result: "v"}
	a := &awaitAdapter{inner: inner, reply: make(chan any, 1)}
	if _, ready := a.Poll(nil); ready {
		t.Fatal("expected first poll to be pending")
	}
	if res, ready := a.Poll(nil); !ready || res != nil {
		t.Fatalf("expected adapter to report ready with nil result, got (%v, %v)", res, ready)
	}
	if v, ok := <-a.reply; !ok || v != "v" {
		t.Fatalf("expected forwarded value, got (%v, %v)", v, ok)
	}
	if _, ok := <-a.reply; ok {
		t.Fatal("expected reply channel closed after forwarding")
	}
	a.Cancel() // after completion: no inner cancel, no double close
	if inner.canceled.Load() {
		t.Fatal("expected Cancel after completion not to cancel the inner future")
	}
}

func TestWorkerCloseWhileBlockedInHomeRun(t *testing.T) {
	w, err := Spawn()
	if err != nil {
		t.Fatalf("Spawn failed: %v", err)
	}
	vm := NewVM(Limits{})
	type result struct {
		v  any
		ok bool
	}
	results := make(chan result, 1)
	var jobRan atomic.Bool
	vm.OnContinue = func(v *VM) {
		h := GetHome(v.Host.Offload)
		val, ok := h.Run(func() any { jobRan.Store(true); return 1 })
		results <- result{val, ok}
	}
	w.Compute(&Running{VM: vm})
	waitForQueued(t, w.fromWorker, toHomeJob)

	closeWithin(t, w, 2*time.Second)
	select {
	case r := <-results:
		if r.ok || r.v != nil {
			t.Fatalf("expected Home.Run to unblock with (nil, false), got (%v, %v)", r.v, r.ok)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Home.Run did not unblock")
	}
	if jobRan.Load() {
		t.Fatal("expected host job not to run when the worker is closed")
	}
	w.Close() // idempotent
}

func TestWorkerCloseWhileBlockedInBlockOn(t *testing.T) {
	w, err := Spawn()
	if err != nil {
		t.Fatalf("Spawn failed: %v", err)
	}
	vm := NewVM(Limits{})
	fut := &stepFuture{readyAt: 1 << 30}
	results := make(chan bool, 1)
	vm.OnContinue = func(v *VM) {
		_, ok := GetHome(v.Host.Offload).BlockOn(fut)
		results <- ok
	}
	w.Compute(&Running{VM: vm})
	waitForQueued(t, w.fromWorker, toHomeAwait)

	closeWithin(t, w, 2*time.Second)
	select {
	case ok := <-results:
		if ok {
			t.Fatal("expected BlockOn to return ok == false after Close")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("BlockOn did not unblock")
	}
	if !fut.canceled.Load() {
		t.Fatal("expected Close to cancel the queued future")
	}
}

func TestWorkerCloseCancelsPendingFuture(t *testing.T) {
	w, err := Spawn()
	if err != nil {
		t.Fatalf("Spawn failed: %v", err)
	}
	fut := &stepFuture{readyAt: 1 << 30}
	w.pending = fut
	closeWithin(t, w, 2*time.Second)
	if !fut.canceled.Load() || w.pending != nil {
		t.Fatal("expected Close to cancel and clear the pending future")
	}
}

func TestWorkerComputeWithoutChannelIsNoop(t *testing.T) {
	var w Worker
	w.Compute(&Running{}) // must not block or panic on a nil channel
}

func TestWorkerPollRegistersWakeAndWakesOnMessage(t *testing.T) {
	w, err := Spawn()
	if err != nil {
		t.Fatalf("Spawn failed: %v", err)
	}
	defer w.Close()

	wakeCh := make(chan struct{}, 1)
	wake := func() {
		select {
		case wakeCh <- struct{}{}:
		default:
		}
	}
	if r, ready := w.Poll(wake); ready || r != nil {
		t.Fatalf("expected empty Poll to return (nil, false), got (%v, %v)", r, ready)
	}
	w.fromWorker.mu.Lock()
	registered := w.fromWorker.wake != nil
	w.fromWorker.mu.Unlock()
	if !registered {
		t.Fatal("expected Poll to register the wake callback when empty")
	}

	// A nil-VM run completes immediately and the Back message triggers the waker.
	run := &Running{}
	w.Compute(run)
	select {
	case <-wakeCh:
	case <-time.After(2 * time.Second):
		t.Fatal("expected waker to fire when a message arrives")
	}
	if r, ready := w.Poll(wake); !ready || r != run {
		t.Fatalf("expected Poll to return the run after wake, got (%v, %v)", r, ready)
	}
}

func TestWorkerPollPendingFutureNotReady(t *testing.T) {
	// Poll returns early while the pending future is not ready and keeps it pending.
	w := &Worker{fromWorker: newHomeQueue()}
	fut := &stepFuture{readyAt: 3}
	w.pending = fut
	if _, ready := w.Poll(nil); ready {
		t.Fatal("expected Poll to be pending")
	}
	if w.pending != fut || fut.polls != 1 {
		t.Fatalf("expected pending future to be polled once and retained, polls=%d", fut.polls)
	}
	if _, ready := w.Poll(nil); ready {
		t.Fatal("expected Poll to be pending on second poll")
	}

	// Once ready, Poll clears pending and proceeds to the queue (closed here).
	run := &Running{}
	w.fromWorker.send(toHomeMsg{kind: toHomeBack, run: run})
	if r, ready := w.Poll(nil); !ready || r != run || w.pending != nil {
		t.Fatalf("expected ready Poll to return run, got (%v, %v) pending=%v", r, ready, w.pending)
	}
	w.fromWorker.close()
	if r, ready := w.Poll(nil); ready || r != nil {
		t.Fatal("expected Poll on closed queue to return (nil, false)")
	}
}

func TestWorkerPollRunsJobsInOrder(t *testing.T) {
	w := &Worker{fromWorker: newHomeQueue()}
	var order []int
	w.fromWorker.send(toHomeMsg{kind: toHomeJob, job: func() { order = append(order, 1) }})
	w.fromWorker.send(toHomeMsg{kind: toHomeJob, job: func() { order = append(order, 2) }})
	run := &Running{}
	w.fromWorker.send(toHomeMsg{kind: toHomeBack, run: run})
	if r, ready := w.Poll(func() {}); !ready || r != run {
		t.Fatal("expected Poll to return the run after executing jobs")
	}
	if len(order) != 2 || order[0] != 1 || order[1] != 2 {
		t.Fatalf("expected jobs to run in FIFO order, got %v", order)
	}
}

func TestWorkerReclaimWhenWorkerPanics(t *testing.T) {
	w, err := Spawn()
	if err != nil {
		t.Fatalf("Spawn failed: %v", err)
	}
	defer w.Close()
	vm := NewVM(Limits{})
	vm.OnContinue = func(_ *VM) { panic("worker boom") }
	w.Compute(&Running{VM: vm})
	if back := w.Reclaim(); back != nil {
		t.Fatalf("expected Reclaim to return nil after worker panic, got %v", back)
	}
}

func TestWorkerReclaimCancelsQueuedJobAndAwait(t *testing.T) {
	w, err := Spawn()
	if err != nil {
		t.Fatalf("Spawn failed: %v", err)
	}
	defer w.Close()

	fut := &stepFuture{readyAt: 1}
	var runOk, awaitOk, jobRan atomic.Bool
	runOk.Store(true)
	awaitOk.Store(true)
	vm := NewVM(Limits{})
	vm.OnContinue = func(v *VM) {
		h := GetHome(v.Host.Offload)
		_, ok := h.Run(func() any { jobRan.Store(true); return nil })
		runOk.Store(ok)
		_, ok = h.BlockOn(fut)
		awaitOk.Store(ok)
	}
	run := &Running{VM: vm}
	w.Compute(run)

	// Reclaim without polling: the job and await arrive while Reclaim is waiting.
	back := w.Reclaim()
	if back != run {
		t.Fatal("expected Reclaim to return the original Running")
	}
	if runOk.Load() || awaitOk.Load() || jobRan.Load() {
		t.Fatalf("expected job and await canceled: runOk=%v awaitOk=%v jobRan=%v", runOk.Load(), awaitOk.Load(), jobRan.Load())
	}
	if !fut.canceled.Load() || fut.polls != 0 {
		t.Fatal("expected awaited future canceled without being polled")
	}
}

func TestWorkerReclaimOnClosedQueue(t *testing.T) {
	w := &Worker{fromWorker: newHomeQueue()}
	w.fromWorker.send(toHomeMsg{kind: toHomeJob}) // nil cancel must not panic
	w.fromWorker.close()
	if back := w.Reclaim(); back != nil {
		t.Fatal("expected Reclaim on closed queue to return nil")
	}
}

func TestComputeRunHooksAndMeters(t *testing.T) {
	// Nil Running and nil VM are ignored.
	computeRun(nil, &Home{})
	computeRun(&Running{}, &Home{})

	home := &Home{}
	vm := NewVM(Limits{Clock: ClockThreadCPU})
	vm.StackBudget = 7
	vm.CPU.Total = 5 * time.Millisecond
	var seenHome *Home
	var cpuActive bool
	var budget int
	var drove bool
	vm.OnContinue = func(v *VM) {
		seenHome = GetHome(v.Host.Offload)
		cpuActive = v.CPU.Active
		budget = v.StackBudget
	}
	vm.OnDrive = func(_ *VM) { drove = true }
	computeRun(&Running{VM: vm}, home)
	if seenHome != home || !cpuActive || budget != RunStackBudget || !drove {
		t.Fatalf("unexpected compute state: home=%v cpuActive=%v budget=%d drove=%v", seenHome == home, cpuActive, budget, drove)
	}
	if vm.CPU.Active || vm.CPU.EnteredAt.IsZero() {
		t.Fatal("expected CPU meter entered then left")
	}
	if vm.CPU.Total != 5*time.Millisecond {
		t.Fatal("expected Leave(false) not to accumulate CPU time")
	}
	if GetHome(vm.Host.Offload) != nil {
		t.Fatal("expected Home cleared after compute")
	}

	// A suspended continuation skips OnDrive; no CPU meter and no hooks are fine.
	vm2 := NewVM(Limits{})
	vm2.OnContinue = func(v *VM) { v.Suspended = true }
	vm2.OnDrive = func(_ *VM) { t.Error("OnDrive must not run when suspended") }
	computeRun(&Running{VM: vm2}, home)
	if vm2.CPU != nil {
		t.Fatal("expected no CPU meter to be created")
	}
	vm3 := NewVM(Limits{})
	computeRun(&Running{VM: vm3}, home)
	if vm3.StackBudget != RunStackBudget || GetHome(vm3.Host.Offload) != nil {
		t.Fatal("expected hookless compute to set budget and clear Home")
	}
}

func TestRunComputeCatchPanic(t *testing.T) {
	vm := NewVM(Limits{})
	vm.OnContinue = func(_ *VM) { panic(42) }
	msg := runComputeCatchPanic(&Running{VM: vm}, &Home{})
	if msg.kind != toHomePanicked || msg.panicV != 42 {
		t.Fatalf("expected panicked message with value 42, got %+v", msg)
	}
	r := &Running{}
	msg = runComputeCatchPanic(r, &Home{})
	if msg.kind != toHomeBack || msg.run != r {
		t.Fatalf("expected back message, got %+v", msg)
	}
}
