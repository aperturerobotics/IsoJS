// Package exec provides a lightweight executor for driving host futures without
// an external runtime: a blocking single-future driver, a set of individually
// woken tasks, and a shared deadline timer.
package exec

import (
	"container/heap"
	"sync"
	"time"
)

const wakeBufferSize = 1

// Waker notifies an executor or task set that a future may be able to make progress.
type Waker interface {
	// Wake schedules the owner of the waker to be polled again.
	Wake()
}

// WakerFunc adapts a function to the Waker interface.
type WakerFunc func()

// Wake invokes f if it is non-nil.
func (f WakerFunc) Wake() {
	if f != nil {
		f()
	}
}

// Context carries the Waker supplied to a Future during polling.
type Context struct {
	waker Waker
}

// NewContext returns a Context associated with waker.
func NewContext(waker Waker) *Context {
	return &Context{waker: waker}
}

// Waker returns the Waker stored in the Context.
func (c *Context) Waker() Waker {
	if c == nil {
		return nil
	}
	return c.waker
}

// Ready returns a completed Poll containing value.
func Ready[T any](value T) Poll[T] {
	return Poll[T]{Value: value, Ready: true}
}

// Pending returns an incomplete Poll.
func Pending[T any]() Poll[T] {
	return Poll[T]{}
}

// Future represents an asynchronous computation driven by polling with a Context.
type Future[T any] interface {
	// Poll polls the future once, using cx to schedule another poll.
	Poll(cx *Context) Poll[T]
}

// FutureFunc adapts a polling function to the Future interface.
type FutureFunc[T any] func(cx *Context) Poll[T]

// Poll invokes f with cx.
func (f FutureFunc[T]) Poll(cx *Context) Poll[T] {
	return f(cx)
}

// BoxFuture is a dynamically dispatched Future owned by the executor.
type BoxFuture[T any] = Future[T]

// Canceler is an optional interface that a Future may implement to release
// resources when cancelled via Tasks.Clear or a rejected Home.Run.
type Canceler interface {
	// Cancel cancels the work behind a future that will not be polled again.
	Cancel()
}

func cancelFuture[T any](f BoxFuture[T]) {
	if c, ok := any(f).(Canceler); ok {
		c.Cancel()
	}
}

// Home runs an initial future poll on the goroutine or executor driving a run.
// Run returns false if the run is shutting down and fn was not executed.
type Home interface {
	// Run runs fn on the context that owns the future and reports whether it ran.
	Run(fn func()) bool
}

// HomeFunc adapts a function to the Home interface.
type HomeFunc func(fn func()) bool

// Run invokes h(fn).
func (h HomeFunc) Run(fn func()) bool {
	return h(fn)
}

// ---------- BlockOn ----------

// BlockOn drives future to completion on the calling goroutine, parking until
// woken whenever the future returns Pending. It returns the zero value and
// false if future is nil.
func BlockOn[T any](future Future[T]) (T, bool) {
	// Park on a 1-buffered channel so wakes before blocking are never lost.
	if future == nil {
		var zero T
		return zero, false
	}
	wakeCh := make(chan struct{}, wakeBufferSize)
	waker := WakerFunc(func() {
		select {
		case wakeCh <- struct{}{}:
		default:
		}
	})
	cx := NewContext(waker)
	for {
		if res := future.Poll(cx); res.Ready {
			return res.Value, true
		}
		<-wakeCh
	}
}

// ---------- Task set ----------

type readyEntry struct {
	index int
	gen   uint64
}

// sharedState tracks woken task indices and the parent waker notified on wakeups.
type sharedState struct {
	mu     sync.Mutex
	ready  []readyEntry
	queued map[readyEntry]struct{}
	parent Waker
}

func (s *sharedState) wakeTask(entry readyEntry) {
	// Record the task once per poll cycle, then notify the parent outside the lock.
	s.mu.Lock()
	if s.queued == nil {
		s.queued = make(map[readyEntry]struct{})
	}
	if _, exists := s.queued[entry]; !exists {
		s.queued[entry] = struct{}{}
		s.ready = append(s.ready, entry)
	}
	parent := s.parent
	s.mu.Unlock()

	// Wake the parent outside the lock.
	if parent != nil {
		parent.Wake()
	}
}

func (s *sharedState) wakeParent() {
	// Snapshot the current parent under the lock before invoking it.
	s.mu.Lock()
	parent := s.parent
	s.mu.Unlock()

	if parent != nil {
		parent.Wake()
	}
}

type taskWaker struct {
	entry  readyEntry
	shared *sharedState
}

// Wake wakes the task through the shared ready queue.
func (w *taskWaker) Wake() {
	w.shared.wakeTask(w.entry)
}

type parentWaker struct {
	shared *sharedState
}

// Wake wakes the parent of the shared state.
func (w *parentWaker) Wake() {
	w.shared.wakeParent()
}

type slot[T any] struct {
	future BoxFuture[T]
	waker  Waker
	tag    uint32
	gen    uint64
}

// ---------- Shared timer ----------

type deadline struct {
	at    time.Time
	waker Waker
}

type deadlineHeap []deadline

// Len returns the number of pending deadlines.
func (h deadlineHeap) Len() int { return len(h) }

// Less orders deadlines by their wake time.
func (h deadlineHeap) Less(i, j int) bool { return h[i].at.Before(h[j].at) }

// Swap swaps two deadlines.
func (h deadlineHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }

// Push appends a deadline for the heap package.
func (h *deadlineHeap) Push(x any) {
	*h = append(*h, x.(deadline))
}

// Pop removes the last deadline for the heap package.
func (h *deadlineHeap) Pop() any {
	// Take the last entry and clear its slot so the waker is released.
	old := *h
	n := len(old)
	item := old[n-1]
	old[n-1] = deadline{}
	*h = old[:n-1]
	return item
}

type sharedTimer struct {
	mu     sync.Mutex
	queue  deadlineHeap
	signal chan struct{}
}

func newSharedTimer() *sharedTimer {
	tm := &sharedTimer{
		signal: make(chan struct{}, wakeBufferSize),
	}
	go tm.run()
	return tm
}

func (tm *sharedTimer) schedule(at time.Time, waker Waker) {
	tm.mu.Lock()
	heap.Push(&tm.queue, deadline{at: at, waker: waker})
	tm.mu.Unlock()

	select {
	case tm.signal <- struct{}{}:
	default:
	}
}

func (tm *sharedTimer) run() {
	var timer *time.Timer
	for {
		// Pop every expired deadline and, if none expired, compute the wait
		// until the earliest pending one.
		tm.mu.Lock()
		now := time.Now()
		var due []Waker
		for len(tm.queue) > 0 && !tm.queue[0].at.After(now) {
			d := heap.Pop(&tm.queue).(deadline)
			due = append(due, d.waker)
		}
		hasNext := len(tm.queue) > 0
		var waitDur time.Duration
		if len(due) == 0 && hasNext {
			waitDur = tm.queue[0].at.Sub(now)
		}
		tm.mu.Unlock()

		// Wake expired deadlines outside the lock so wakers may safely re-enter
		// WakeAt, then recompute the clock and next deadline from scratch.
		if len(due) > 0 {
			for _, w := range due {
				w.Wake()
			}
			continue
		}

		// Nothing scheduled: park until a new deadline is signalled.
		if !hasNext {
			<-tm.signal
			continue
		}

		// Sleep until the earliest deadline or until a new one is scheduled.
		if timer == nil {
			timer = time.NewTimer(waitDur)
		} else {
			timer.Reset(waitDur)
		}

		select {
		case <-timer.C:
		case <-tm.signal:
			timer.Stop()
		}
	}
}

// globalTimer starts the shared timer goroutine on first use.
var globalTimer = sync.OnceValue(newSharedTimer)

// WakeAt schedules waker to be woken at or after at using a single shared timer
// goroutine started lazily on first use. A nil waker is ignored.
func WakeAt(at time.Time, waker Waker) {
	if waker == nil {
		return
	}
	globalTimer().schedule(at, waker)
}
