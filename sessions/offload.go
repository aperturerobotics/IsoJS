package sessions

import (
	"sync"
	"sync/atomic"
	"time"
)

// OffloadAfter is how long a run may compute on the driving goroutine without stopping
// before moving to a dedicated worker goroutine.
const OffloadAfter = time.Millisecond

// Offload holds a run's offload timing and the Home channel used to hand host work back
// to the driving goroutine while computing on a worker.
type Offload struct {
	// At is when the run's current compute stretch began, or nil when it is not
	// computing.
	At *time.Time
	// Due is set once the stretch has run past OffloadAfter.
	Due bool
	// Home is the handle for host work handed back to the driving goroutine, or
	// nil when the run is not offloaded.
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
const (
	homeQueueHasItems uint32 = 1 << 0
	homeQueueClosed   uint32 = 1 << 1
)

type homeQueue struct {
	state  atomic.Uint32
	mu     sync.Mutex
	cond   sync.Cond
	items  []toHomeMsg
	head   int
	wake   func()
	closed bool
}

func newHomeQueue() *homeQueue {
	q := &homeQueue{}
	q.cond.L = &q.mu
	return q
}

func (q *homeQueue) syncStateLocked() {
	var st uint32
	if q.head < len(q.items) {
		st |= homeQueueHasItems
	}
	if q.closed {
		st |= homeQueueClosed
	}
	q.state.Store(st)
}

func (q *homeQueue) send(msg toHomeMsg) bool {
	// Enqueue under lock and capture any registered waker to invoke outside the lock.
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return false
	}
	q.items = append(q.items, msg)
	q.state.Store(homeQueueHasItems)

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
	if q.state.Load() == 0 {
		return toHomeMsg{}, false, false
	}
	// Pop the oldest queued message without blocking; returns (msg, ok, closed).
	q.mu.Lock()
	if q.head < len(q.items) {
		msg := q.popLocked()
		q.mu.Unlock()
		return msg, true, false
	}
	closed := q.closed
	q.mu.Unlock()
	return toHomeMsg{}, false, closed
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
		q.syncStateLocked()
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
	q.state.Store(homeQueueClosed)

	// Detach the waker and broadcast so blocked receivers observe the closed queue.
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

// Poll polls the inner future and, once it is ready, delivers the result to the worker's reply channel.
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

// Cancel cancels the inner future and closes the reply channel exactly once.
func (a *awaitAdapter) Cancel() {
	// Cancel the inner future and close the reply channel so the worker unblocks.
	a.once.Do(func() {
		a.inner.Cancel()
		close(a.reply)
	})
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

// computeRun executes one stretch of VM compute on the worker goroutine.
func computeRun(r *Running, home *Home) {
	// A run without a VM has nothing to compute.
	if r == nil || r.VM == nil {
		return
	}

	// Enter CPU accounting and install the Home handle for the duration of the compute stretch.
	vm := r.VM
	if vm.CPU != nil {
		vm.CPU.Enter()
	}
	vm.StackBudget = RunStackBudget
	vm.Host.OffloadState().Home = home

	// Resume the continuation hook, then drive the VM unless it suspended again.
	if vm.OnContinue != nil {
		vm.OnContinue(vm)
	}
	if !vm.Suspended && vm.OnDrive != nil {
		vm.OnDrive(vm)
	}

	// Drop the Home handle and leave CPU accounting.
	vm.Host.OffloadState().Home = nil
	if vm.CPU != nil {
		vm.CPU.Leave(false)
	}
}
