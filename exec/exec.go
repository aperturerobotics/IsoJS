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

// Poll holds the outcome of polling a Future.
type Poll[T any] struct {
	Value T
	Ready bool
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

// Completed holds the tag and output value of a finished task.
type Completed[T any] struct {
	Tag   uint32
	Value T
}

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

func (w *taskWaker) Wake() {
	w.shared.wakeTask(w.entry)
}

type parentWaker struct {
	shared *sharedState
}

func (w *parentWaker) Wake() {
	w.shared.wakeParent()
}

type slot[T any] struct {
	future BoxFuture[T]
	waker  Waker
	tag    uint32
	gen    uint64
}

// Tasks holds the host futures a run currently has in flight. Each task has its
// own waker so only woken tasks are polled again. The zero value is ready to use.
type Tasks[T any] struct {
	slots   []*slot[T]
	free    []int
	live    int
	nextGen uint64
	shared  sharedState
}

// NewTasks returns an empty Tasks set.
func NewTasks[T any]() *Tasks[T] {
	return &Tasks[T]{}
}

// IsEmpty reports whether there are no tasks currently in flight.
func (t *Tasks[T]) IsEmpty() bool {
	return t.live == 0
}

// Tags returns the tags of all futures currently in flight.
func (t *Tasks[T]) Tags() []uint32 {
	if t.live == 0 {
		return nil
	}
	tags := make([]uint32, 0, t.live)
	for _, s := range t.slots {
		if s != nil {
			tags = append(tags, s.tag)
		}
	}
	return tags
}

// Spawn starts future by polling it once immediately so its work begins on the
// call. If home is non-nil, that initial poll runs through home.Run. A Ready
// result means the future finished immediately and was not stored.
func (t *Tasks[T]) Spawn(tag uint32, future BoxFuture[T], home Home) Poll[T] {
	if future == nil {
		return Pending[T]()
	}

	// Allocate a slot index from the free list or grow the backing slice.
	var index int
	if n := len(t.free); n > 0 {
		index = t.free[n-1]
		t.free = t.free[:n-1]
	} else {
		index = len(t.slots)
		t.slots = append(t.slots, nil)
	}

	t.nextGen++
	gen := t.nextGen
	waker := &taskWaker{
		entry:  readyEntry{index: index, gen: gen},
		shared: &t.shared,
	}

	var res Poll[T]
	ran := true
	if home == nil {
		res = future.Poll(NewContext(waker))
	} else {
		ran = home.Run(func() {
			res = future.Poll(NewContext(waker))
		})
	}

	if !ran {
		cancelFuture(future)
		t.free = append(t.free, index)
		return Pending[T]()
	}
	if res.Ready {
		t.free = append(t.free, index)
		return res
	}

	t.slots[index] = &slot[T]{
		future: future,
		waker:  waker,
		tag:    tag,
		gen:    gen,
	}
	t.live++
	return Pending[T]()
}

// PollReady polls every task woken since the previous call and returns the
// completed ones with their tags in completion order.
func (t *Tasks[T]) PollReady() []Completed[T] {
	t.shared.mu.Lock()
	ready := t.shared.ready
	t.shared.ready = nil
	clear(t.shared.queued)
	t.shared.mu.Unlock()

	if len(ready) == 0 {
		return nil
	}

	var done []Completed[T]
	for _, entry := range ready {
		if entry.index >= len(t.slots) {
			continue
		}
		s := t.slots[entry.index]
		if s == nil || s.gen != entry.gen {
			continue
		}
		if res := s.future.Poll(NewContext(s.waker)); res.Ready {
			t.slots[entry.index] = nil
			t.free = append(t.free, entry.index)
			t.live--
			done = append(done, Completed[T]{Tag: s.tag, Value: res.Value})
		}
	}
	return done
}

// HasReady reports whether at least one task has been woken and awaits polling.
func (t *Tasks[T]) HasReady() bool {
	t.shared.mu.Lock()
	has := len(t.shared.ready) > 0
	t.shared.mu.Unlock()
	return has
}

// SetParent installs the waker notified whenever a task becomes ready, or
// clears it when waker is nil.
func (t *Tasks[T]) SetParent(waker Waker) {
	t.shared.mu.Lock()
	t.shared.parent = waker
	t.shared.mu.Unlock()
}

// ParentWaker returns a Waker that forwards wakes to whichever parent is
// currently installed on t, even if SetParent changes it later.
func (t *Tasks[T]) ParentWaker() Waker {
	return &parentWaker{shared: &t.shared}
}

// Clear cancels every live task (calling Cancel if implemented) and empties the set.
func (t *Tasks[T]) Clear() {
	for i, s := range t.slots {
		if s != nil {
			cancelFuture(s.future)
			t.slots[i] = nil
		}
	}
	t.slots = nil
	t.free = nil
	t.live = 0

	t.shared.mu.Lock()
	t.shared.ready = nil
	clear(t.shared.queued)
	t.shared.mu.Unlock()
}

// ---------- Shared timer ----------

type deadline struct {
	at    time.Time
	waker Waker
}

type deadlineHeap []deadline

func (h deadlineHeap) Len() int           { return len(h) }
func (h deadlineHeap) Less(i, j int) bool { return h[i].at.Before(h[j].at) }
func (h deadlineHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }

func (h *deadlineHeap) Push(x any) {
	*h = append(*h, x.(deadline))
}

func (h *deadlineHeap) Pop() any {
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

var (
	globalTimerOnce sync.Once
	globalTimer     *sharedTimer
)

// WakeAt schedules waker to be woken at or after at using a single shared timer
// goroutine started lazily on first use. A nil waker is ignored.
func WakeAt(at time.Time, waker Waker) {
	if waker == nil {
		return
	}
	globalTimerOnce.Do(func() {
		globalTimer = newSharedTimer()
	})
	globalTimer.schedule(at, waker)
}
