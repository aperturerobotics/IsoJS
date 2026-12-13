package mobile

import (
	"sync"
	"testing"
	"time"
)

type spyControl struct {
	mu      sync.Mutex
	watched int
	due     int
	ch      chan string
}

func (s *spyControl) Watch() {
	s.mu.Lock()
	s.watched++
	s.mu.Unlock()
	s.ch <- "watch"
}

func (s *spyControl) Due() {
	s.mu.Lock()
	s.due++
	s.mu.Unlock()
	s.ch <- "due"
}

func TestTimerOrderAndPreemption(t *testing.T) {
	timer := NewTimer()
	defer timer.Close()

	// Schedule a later deadline first, then preempt it with an earlier one.
	order := make(chan string, 4)
	now := time.Now()
	timer.Schedule(now.Add(60*time.Millisecond), WakeFire(func() { order <- "late" }))
	timer.Schedule(now.Add(15*time.Millisecond), WakeFire(func() { order <- "early" }))

	first := <-order
	second := <-order
	if first != "early" || second != "late" {
		t.Fatalf("unexpected firing order: %q, %q", first, second)
	}
}

func TestTimerSameTimestampFIFOAndControlActions(t *testing.T) {
	timer := NewTimer()
	defer timer.Close()

	// Equal deadlines break ties by insertion sequence number.
	order := make(chan int, 3)
	at := time.Now().Add(10 * time.Millisecond)
	timer.Schedule(at, WakeFire(func() { order <- 1 }))
	timer.Schedule(at, WakeFire(func() { order <- 2 }))
	timer.Schedule(at, WakeFire(func() { order <- 3 }))

	for want := 1; want <= 3; want++ {
		if got := <-order; got != want {
			t.Fatalf("expected %d, got %d", want, got)
		}
	}

	// Watch and Due notifications dispatch to Control.
	ctrl := &spyControl{ch: make(chan string, 2)}
	timer.Schedule(time.Now().Add(5*time.Millisecond), WatchFire(ctrl))
	timer.Schedule(time.Now().Add(10*time.Millisecond), DueFire(ctrl))

	a, b := <-ctrl.ch, <-ctrl.ch
	if a != "watch" || b != "due" {
		t.Fatalf("unexpected control events: %q, %q", a, b)
	}
}

func TestDefaultSchedule(t *testing.T) {
	done := make(chan struct{})
	Schedule(time.Now().Add(5*time.Millisecond), WakeFire(func() { close(done) }))
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatalf("default Schedule did not fire")
	}
}
