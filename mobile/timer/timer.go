// Package timer schedules deadline callbacks (wakers, watchdogs, and due
// notifications) on a single shared background goroutine using a min-heap.
package timer

import (
	"container/heap"
	"sync"
	"time"
)

// Waker wakes a suspended asynchronous waiter.
type Waker interface {
	Wake()
}

// Controller receives live-run timer notifications.
type Controller interface {
	Watch()
	Due()
}

// FireKind identifies which action a scheduled timer entry performs.
type FireKind uint8

const (
	FireWake FireKind = iota
	FireWatch
	FireDue
)

// Fire describes the callback invoked when a timer deadline expires.
type Fire struct {
	Kind       FireKind
	Waker      Waker
	Controller Controller
}

// WakeFire builds a Fire that wakes w when its deadline arrives.
func WakeFire(w Waker) Fire {
	return Fire{Kind: FireWake, Waker: w}
}

// WatchFire builds a Fire that notifies c.Watch when its deadline arrives.
func WatchFire(c Controller) Fire {
	return Fire{Kind: FireWatch, Controller: c}
}

// DueFire builds a Fire that notifies c.Due when its deadline arrives.
func DueFire(c Controller) Fire {
	return Fire{Kind: FireDue, Controller: c}
}

type entry struct {
	at   time.Time
	seq  uint64
	fire Fire
}

// entryHeap orders timer entries earliest-first, breaking ties by insertion seq.
type entryHeap []entry

func (h entryHeap) Len() int { return len(h) }

func (h entryHeap) Less(i, j int) bool {
	if h[i].at.Equal(h[j].at) {
		return h[i].seq < h[j].seq
	}
	return h[i].at.Before(h[j].at)
}

func (h entryHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }

func (h *entryHeap) Push(x any) { *h = append(*h, x.(entry)) }

func (h *entryHeap) Pop() any {
	old := *h
	n := len(old)
	item := old[n-1]
	*h = old[:n-1]
	return item
}

// Scheduler manages a priority queue of deadline callbacks driven by one
// background goroutine.
type Scheduler struct {
	mu      sync.Mutex
	entries entryHeap
	seq     uint64
	closed  bool
	started bool
	wake    chan struct{}
	done    chan struct{}
}

// NewScheduler creates a new Scheduler whose worker starts on the first Schedule.
func NewScheduler() *Scheduler {
	return &Scheduler{
		wake: make(chan struct{}, 1),
		done: make(chan struct{}),
	}
}

// Schedule queues fire to run at or after at.
func (s *Scheduler) Schedule(at time.Time, fire Fire) {
	// Enqueue under the lock and start the worker lazily if needed.
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.seq++
	earliest := len(s.entries) == 0 || at.Before(s.entries[0].at)
	heap.Push(&s.entries, entry{at: at, seq: s.seq, fire: fire})

	// Launch the background worker on first use.
	if !s.started {
		s.started = true
		go s.run()
	}
	s.mu.Unlock()

	if earliest {
		s.signal()
	}
}

// Close stops the scheduler's background goroutine and waits for it to exit.
func (s *Scheduler) Close() {
	// Mark closed and wake the worker if it was started.
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	started := s.started
	s.mu.Unlock()

	if started {
		s.signal()
		<-s.done
	}
}

func (s *Scheduler) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Scheduler) popDue(now time.Time) (due []Fire, nextAt time.Time, hasNext bool, closed bool) {
	// Pop every entry whose deadline is at or before now.
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, time.Time{}, false, true
	}
	for len(s.entries) > 0 && !s.entries[0].at.After(now) {
		due = append(due, heap.Pop(&s.entries).(entry).fire)
	}
	if len(s.entries) > 0 {
		return due, s.entries[0].at, true, false
	}
	return due, time.Time{}, false, false
}

func (s *Scheduler) run() {
	// Drain due timers, invoke callbacks outside the lock, and sleep until the next deadline.
	defer close(s.done)
	var waitTimer *time.Timer
	defer func() {
		if waitTimer != nil {
			waitTimer.Stop()
		}
	}()

	for {
		now := time.Now()
		due, nextAt, hasNext, closed := s.popDue(now)
		if closed {
			return
		}
		if len(due) > 0 {
			for _, f := range due {
				invoke(f)
			}
			continue
		}

		// Park until either a new earlier entry arrives or the next deadline expires.
		if !hasNext {
			<-s.wake
			continue
		}
		delay := nextAt.Sub(now)
		if delay <= 0 {
			continue
		}
		if waitTimer == nil {
			waitTimer = time.NewTimer(delay)
		} else {
			if !waitTimer.Stop() {
				select {
				case <-waitTimer.C:
				default:
				}
			}
			waitTimer.Reset(delay)
		}
		select {
		case <-waitTimer.C:
		case <-s.wake:
		}
	}
}

func invoke(f Fire) {
	switch f.Kind {
	case FireWake:
		if f.Waker != nil {
			f.Waker.Wake()
		}
	case FireWatch:
		if f.Controller != nil {
			f.Controller.Watch()
		}
	case FireDue:
		if f.Controller != nil {
			f.Controller.Due()
		}
	}
}

var (
	defaultOnce sync.Once
	defaultInst *Scheduler
)

// Schedule queues fire on the process-wide shared timer scheduler.
func Schedule(at time.Time, fire Fire) {
	defaultOnce.Do(func() {
		defaultInst = NewScheduler()
	})
	defaultInst.Schedule(at, fire)
}
