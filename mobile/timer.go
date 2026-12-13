// Package mobile provides the shared deadline timer for live runs.
// One worker goroutine sleeps until the earliest deadline, waking sleepers,
// slice watchdogs, and delayed post flushes without polling between deadlines.
package mobile

import (
	"container/heap"
	"sync"
	"time"
)

// Control receives slice budget watchdog and due-post notifications from the timer.
type Control interface {
	// Watch is called when a slice budget deadline arrives.
	Watch()
	// Due is called when the encoder's held-back posts are due.
	Due()
}

// FireKind selects the action performed when a scheduled deadline expires.
type FireKind uint8

const (
	// FireWake calls the wake function.
	FireWake FireKind = iota
	// FireWatch calls the control's Watch.
	FireWatch
	// FireDue calls the control's Due.
	FireDue
)

// WakeFire constructs a Fire that invokes fn when due.
func WakeFire(fn func()) Fire {
	return Fire{Kind: FireWake, Wake: fn}
}

// WatchFire constructs a Fire that calls control.Watch() when due.
func WatchFire(control Control) Fire {
	return Fire{Kind: FireWatch, Control: control}
}

// DueFire constructs a Fire that calls control.Due() when due.
func DueFire(control Control) Fire {
	return Fire{Kind: FireDue, Control: control}
}

type timerEntry struct {
	at   time.Time
	seq  uint64
	fire Fire
}

type entryHeap []timerEntry

// Len returns the number of entries.
func (h entryHeap) Len() int { return len(h) }

// Less reports whether entry i is due before entry j.
func (h entryHeap) Less(i, j int) bool {
	if !h[i].at.Equal(h[j].at) {
		return h[i].at.Before(h[j].at)
	}
	return h[i].seq < h[j].seq
}

// Swap swaps entries i and j.
func (h entryHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }

// Push appends x, which must be a timer entry.
func (h *entryHeap) Push(x any) {
	*h = append(*h, x.(timerEntry))
}

// Pop removes and returns the last entry, as the heap package requires.
func (h *entryHeap) Pop() any {
	// Take the last entry off the heap and return it.
	old := *h
	n := len(old)
	item := old[n-1]
	*h = old[:n-1]
	return item
}

// Timer schedules deadlines on a single background goroutine backed by a min-heap.
type Timer struct {
	mu      sync.Mutex
	entries entryHeap
	seq     uint64
	closed  bool
	wakeup  chan struct{}
	done    chan struct{}
}

// NewTimer starts a Timer and its background worker goroutine.
func NewTimer() *Timer {
	t := &Timer{
		wakeup: make(chan struct{}, 1),
		done:   make(chan struct{}),
	}
	go t.run()
	return t
}

// Schedule enqueues fire to run at or after at.
func (t *Timer) Schedule(at time.Time, fire Fire) {
	// Enqueue the entry unless the timer is closed.
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return
	}
	t.seq++
	earliest := len(t.entries) == 0 || at.Before(t.entries[0].at)
	heap.Push(&t.entries, timerEntry{at: at, seq: t.seq, fire: fire})
	t.mu.Unlock()

	// Only notify the worker when the new deadline becomes the earliest pending entry.
	if earliest {
		select {
		case t.wakeup <- struct{}{}:
		default:
		}
	}
}

// Close stops the Timer worker goroutine and waits for it to exit.
func (t *Timer) Close() {
	// Mark the timer closed.
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return
	}
	t.closed = true
	t.mu.Unlock()

	// Wake the worker and wait for it to exit.
	select {
	case t.wakeup <- struct{}{}:
	default:
	}
	<-t.done
}

func (t *Timer) run() {
	defer close(t.done)
	var waitTimer *time.Timer
	defer func() {
		if waitTimer != nil {
			waitTimer.Stop()
		}
	}()

	for {
		// Drain all entries whose deadline has arrived while holding the lock.
		t.mu.Lock()
		if t.closed {
			t.mu.Unlock()
			return
		}
		now := time.Now()
		var due []Fire
		for len(t.entries) > 0 && !t.entries[0].at.After(now) {
			entry := heap.Pop(&t.entries).(timerEntry)
			due = append(due, entry.fire)
		}
		if len(due) > 0 {
			t.mu.Unlock()
			for _, f := range due {
				f.run()
			}
			continue
		}

		// No entry is due yet: sleep until the earliest deadline or a wakeup signal.
		if len(t.entries) == 0 {
			t.mu.Unlock()
			<-t.wakeup
			continue
		}
		wait := time.Until(t.entries[0].at)
		t.mu.Unlock()
		if wait <= 0 {
			continue
		}
		if waitTimer == nil {
			waitTimer = time.NewTimer(wait)
		} else {
			if !waitTimer.Stop() {
				select {
				case <-waitTimer.C:
				default:
				}
			}
			waitTimer.Reset(wait)
		}
		select {
		case <-waitTimer.C:
		case <-t.wakeup:
		}
	}
}

// defaultTimer returns the shared process-wide Timer, starting it on first use.
var defaultTimer = sync.OnceValue(NewTimer)

// Schedule registers fire on the shared process-wide Timer.
func Schedule(at time.Time, fire Fire) {
	defaultTimer().Schedule(at, fire)
}
