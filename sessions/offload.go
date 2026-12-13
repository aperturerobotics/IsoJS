package sessions

import (
	"sync"
	"time"
)

// OffloadAfter is how long a run may compute on the driving goroutine without stopping
// before moving to a dedicated worker goroutine.
const OffloadAfter = time.Millisecond

// Offload holds a run's offload timing and the Home channel used to hand host work back
// to the driving goroutine while computing on a worker.
type Offload struct {
	At   *time.Time
	Due  bool
	Home *Home
}

// GetHome returns the Home handle for an active offloaded run, or nil if not offloaded.
func GetHome(offload *Offload) *Home {
	if offload == nil {
		return nil
	}
	return offload.Home
}

// Future represents an asynchronous operation polled cooperatively on the driving goroutine
// while a worker waits for its result.
type Future interface {
	// Poll advances the future and returns (result, true) when ready or (nil, false) when pending.
	Poll(wake func()) (any, bool)
	// Cancel releases any resources held by the future when the run is reclaimed.
	Cancel()
}

type toHomeKind uint8

const (
	toHomeJob toHomeKind = iota
	toHomeAwait
	toHomeBack
	toHomePanicked
)

type toHomeMsg struct {
	kind   toHomeKind
	job    func()
	cancel func()
	future Future
	run    *Running
	panicV any
}

// homeQueue is an unbounded mutex-protected FIFO queue with wake callback support,
// ensuring worker sends never block the worker goroutine.
type homeQueue struct {
	mu     sync.Mutex
	items  []toHomeMsg
	head   int
	wake   func()
	closed bool
	cond   *sync.Cond
}

func newHomeQueue() *homeQueue {
	q := &homeQueue{}
	q.cond = sync.NewCond(&q.mu)
	return q
}

func (q *homeQueue) send(msg toHomeMsg) bool {
	// Enqueue under lock and capture any registered waker to invoke outside the lock.
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return false
	}
	q.items = append(q.items, msg)

	// Capture and invoke any registered waker outside the queue lock.
	wake := q.wake
	q.wake = nil
	q.cond.Signal()
	q.mu.Unlock()
	if wake != nil {
		wake()
	}
	return true
}

func (q *homeQueue) tryRecv() (toHomeMsg, bool, bool) {
	// Pop the oldest queued message without blocking; returns (msg, ok, closed).
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.head < len(q.items) {
		return q.popLocked(), true, false
	}
	return toHomeMsg{}, false, q.closed
}

func (q *homeQueue) recv() (toHomeMsg, bool) {
	// Block until a message is available or the queue is closed.
	q.mu.Lock()
	defer q.mu.Unlock()
	for q.head == len(q.items) && !q.closed {
		q.cond.Wait()
	}
	if q.head == len(q.items) {
		return toHomeMsg{}, false
	}
	return q.popLocked(), true
}

const homeQueueCompactThreshold = 64

// popLocked removes and returns the oldest queued message. The popped slot is zeroed so
// closures, futures, and *Running values are not retained by the backing array. The
// caller must hold q.mu and ensure the queue is non-empty.
func (q *homeQueue) popLocked() toHomeMsg {
	// Pop at head, clear references in the backing array, and reset/compact to preserve capacity.
	msg := q.items[q.head]
	q.items[q.head] = toHomeMsg{}
	q.head++
	if q.head == len(q.items) {
		q.items = q.items[:0]
		q.head = 0
	} else if q.head >= homeQueueCompactThreshold && q.head*2 >= len(q.items) {
		remaining := copy(q.items, q.items[q.head:])
		clear(q.items[remaining:])
		q.items = q.items[:remaining]
		q.head = 0
	}
	return msg
}

func (q *homeQueue) setWaker(wake func()) {
	q.mu.Lock()
	q.wake = wake
	q.mu.Unlock()
}

func (q *homeQueue) close() {
	// Mark queue closed, drain queued messages, wake any blocked receivers, and notify the
	// registered waker.
	q.mu.Lock()
	q.closed = true
	drained := q.items[q.head:]
	q.items = nil
	q.head = 0

	wake := q.wake
	q.wake = nil
	q.cond.Broadcast()
	q.mu.Unlock()

	// Cancel drained jobs and awaits outside the lock so a worker blocked in Home.Run or
	// Home.BlockOn unblocks instead of deadlocking Worker.Close.
	for i := range drained {
		msg := drained[i]
		drained[i] = toHomeMsg{}
		switch msg.kind {
		case toHomeJob:
			if msg.cancel != nil {
				msg.cancel()
			}
		case toHomeAwait:
			if msg.future != nil {
				msg.future.Cancel()
			}
		}
	}
	if wake != nil {
		wake()
	}
}

// Home is the worker's handle back to the driving goroutine for running synchronous host
// callbacks and cooperatively polling host futures.
type Home struct {
	queue *homeQueue
}

// Run executes f on the driving goroutine and waits for its result.
// Returns (nil, false) if the run is being reclaimed or closed.
func (h *Home) Run(f func() any) (any, bool) {
	// Send a job that delivers its return value or closes reply on cancellation.
	reply := make(chan any, 1)
	var closeOnce sync.Once
	closeReply := func() { closeOnce.Do(func() { close(reply) }) }
	ok := h.queue.send(toHomeMsg{
		kind: toHomeJob,
		job: func() {
			defer closeReply()
			reply <- f()
		},
		cancel: closeReply,
	})
	if !ok {
		closeReply()
		return nil, false
	}
	val, received := <-reply
	return val, received
}

// RunOnHome is a typed wrapper around Home.Run.
func RunOnHome[R any](h *Home, f func() R) (R, bool) {
	raw, ok := h.Run(func() any { return f() })
	if !ok {
		var zero R
		return zero, false
	}
	return raw.(R), true
}

type awaitAdapter struct {
	inner Future
	reply chan any
	once  sync.Once
}

func (a *awaitAdapter) Poll(wake func()) (any, bool) {
	// Poll the underlying future and forward the completed value to the waiting worker.
	res, ready := a.inner.Poll(wake)
	if !ready {
		return nil, false
	}
	a.once.Do(func() {
		a.reply <- res
		close(a.reply)
	})
	return nil, true
}

func (a *awaitAdapter) Cancel() {
	// Cancel the inner future and close the reply channel so the worker unblocks.
	a.once.Do(func() {
		a.inner.Cancel()
		close(a.reply)
	})
}

// BlockOn drives future cooperatively on the driving goroutine while the worker waits for
// its result. Returns (nil, false) if the run is reclaimed before the future completes.
func (h *Home) BlockOn(future Future) (any, bool) {
	// Wrap the future with a reply channel and hand it to the driving goroutine.
	reply := make(chan any, 1)
	adapter := &awaitAdapter{inner: future, reply: reply}
	if !h.queue.send(toHomeMsg{kind: toHomeAwait, future: adapter}) {
		adapter.Cancel()
		return nil, false
	}
	val, received := <-reply
	return val, received
}

// Worker owns a background goroutine that executes stretches of VM compute off the
// driving goroutine while routing host work back through Home.
type Worker struct {
	toWorker   chan *Running
	fromWorker *homeQueue
	pending    Future
	wg         sync.WaitGroup
	closeOnce  sync.Once
}

// Spawn starts a new offload Worker goroutine.
func Spawn() (*Worker, error) {
	// Wire the run channel and home queue, then launch the worker loop.
	toWorker := make(chan *Running, 1)
	fromWorker := newHomeQueue()
	home := &Home{queue: fromWorker}
	w := &Worker{
		toWorker:   toWorker,
		fromWorker: fromWorker,
	}
	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		for r := range toWorker {
			msg := runComputeCatchPanic(r, home)
			if !home.queue.send(msg) {
				return
			}
		}
	}()
	return w, nil
}

func runComputeCatchPanic(r *Running, home *Home) (msg toHomeMsg) {
	// Catch any panic during worker compute so it can be re-panicked on the driving goroutine.
	defer func() {
		if p := recover(); p != nil {
			msg = toHomeMsg{kind: toHomePanicked, panicV: p}
		}
	}()
	computeRun(r, home)
	return toHomeMsg{kind: toHomeBack, run: r}
}

// Compute hands r to the worker goroutine for its next stretch of compute.
func (w *Worker) Compute(r *Running) {
	if w.toWorker != nil {
		w.toWorker <- r
	}
}

// Poll drives any pending awaited future and executes host jobs handed back by the worker
// until the run returns (r, true) or blocks waiting for the worker (nil, false).
func (w *Worker) Poll(wake func()) (*Running, bool) {
	// Cooperatively drain pending futures and worker messages, re-checking once after registering wake.
	registered := false
	for {
		if w.pending != nil {
			_, ready := w.pending.Poll(wake)
			if !ready {
				return nil, false
			}
			w.pending = nil
			registered = false
		}
		msg, ok, closed := w.fromWorker.tryRecv()
		if ok {
			switch msg.kind {
			case toHomeJob:
				msg.job()
			case toHomeAwait:
				w.pending = msg.future
			case toHomeBack:
				return msg.run, true
			case toHomePanicked:
				panic(msg.panicV)
			}
			continue
		}
		if closed {
			return nil, false
		}
		if registered {
			return nil, false
		}
		w.fromWorker.setWaker(wake)
		registered = true
	}
}

// Reclaim waits for the run to come back from the worker without executing any host jobs
// or futures, canceling any pending awaited future so the worker unblocks cleanly.
func (w *Worker) Reclaim() *Running {
	// Cancel any pending future first so the worker unblocks from BlockOn.
	if w.pending != nil {
		w.pending.Cancel()
		w.pending = nil
	}
	for {
		msg, ok := w.fromWorker.recv()
		if !ok {
			return nil
		}
		switch msg.kind {
		case toHomeJob:
			// Discard job without running host code and unblock the waiting worker.
			if msg.cancel != nil {
				msg.cancel()
			}
		case toHomeAwait:
			msg.future.Cancel()
		case toHomeBack:
			return msg.run
		case toHomePanicked:
			return nil
		}
	}
}

// Close stops the worker goroutine and waits for it to exit.
func (w *Worker) Close() {
	w.closeOnce.Do(func() {
		// Cancel pending future, close channels, and wait for the worker goroutine to exit.
		if w.pending != nil {
			w.pending.Cancel()
			w.pending = nil
		}
		close(w.toWorker)
		w.fromWorker.close()
		w.wg.Wait()
	})
}

// computeRun executes one stretch of VM compute on the worker goroutine.
func computeRun(r *Running, home *Home) {
	// Enter CPU accounting and install the Home handle for the duration of the compute stretch.
	if r == nil || r.VM == nil {
		return
	}
	vm := r.VM
	if vm.CPU != nil {
		vm.CPU.Enter()
	}
	vm.StackBudget = RunStackBudget
	vm.Host.OffloadState().Home = home
	if vm.OnContinue != nil {
		vm.OnContinue(vm)
	}
	if !vm.Suspended && vm.OnDrive != nil {
		vm.OnDrive(vm)
	}
	vm.Host.OffloadState().Home = nil
	if vm.CPU != nil {
		vm.CPU.Leave(false)
	}
}
