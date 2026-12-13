package timer

import (
	"container/heap"
	"sync"
	"time"
)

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

	// Wake the worker when the new entry is due before every queued one.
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

	// Wake the worker and wait for it to exit.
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
