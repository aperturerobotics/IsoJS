// Package timer schedules deadline callbacks (wakers, watchdogs, and due
// notifications) on a single shared background goroutine using a min-heap.
package timer

import (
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
