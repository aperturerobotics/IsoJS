package timer

import (
	"sync"
	"testing"
	"time"
)

type funcWaker func()

func (f funcWaker) Wake() { f() }

type mockController struct {
	mu      sync.Mutex
	events  []string
	doneCh  chan struct{}
	wantLen int
}

func (m *mockController) record(ev string) {
	m.mu.Lock()
	m.events = append(m.events, ev)
	done := len(m.events) == m.wantLen
	m.mu.Unlock()
	if done && m.doneCh != nil {
		close(m.doneCh)
	}
}

func (m *mockController) Watch() { m.record("watch") }
func (m *mockController) Due()   { m.record("due") }

func TestSchedulerOrderingAndPreemption(t *testing.T) {
	// Schedule a later deadline first, then an earlier one, and verify firing order.
	s := NewScheduler()
	defer s.Close()

	var mu sync.Mutex
	var order []string
	done := make(chan struct{})
	record := func(name string) {
		mu.Lock()
		order = append(order, name)
		finished := len(order) == 3
		mu.Unlock()
		if finished {
			close(done)
		}
	}

	now := time.Now()
	s.Schedule(now.Add(40*time.Millisecond), WakeFire(funcWaker(func() { record("third") })))
	s.Schedule(now.Add(10*time.Millisecond), WakeFire(funcWaker(func() { record("first") })))
	s.Schedule(now.Add(10*time.Millisecond), WakeFire(funcWaker(func() { record("second") })))

	// Wait for all three callbacks to fire in deadline + FIFO sequence order.
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for scheduled timers")
	}

	mu.Lock()
	defer mu.Unlock()
	want := []string{"first", "second", "third"}
	if len(order) != len(want) {
		t.Fatalf("got %v, want %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("order[%d] = %q, want %q (all=%v)", i, order[i], want[i], order)
		}
	}
}

func TestSchedulerWatchAndDueAndRecursiveSchedule(t *testing.T) {
	// Verify Watch, Due, and scheduling from inside a callback do not deadlock.
	s := NewScheduler()
	defer s.Close()

	ctrl := &mockController{
		doneCh:  make(chan struct{}),
		wantLen: 2,
	}
	recursiveDone := make(chan struct{})

	now := time.Now()
	s.Schedule(now.Add(5*time.Millisecond), WatchFire(ctrl))
	s.Schedule(now.Add(15*time.Millisecond), DueFire(ctrl))
	s.Schedule(now.Add(5*time.Millisecond), WakeFire(funcWaker(func() {
		s.Schedule(time.Now().Add(5*time.Millisecond), WakeFire(funcWaker(func() {
			close(recursiveDone)
		})))
	})))

	select {
	case <-ctrl.doneCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for controller events")
	}
	select {
	case <-recursiveDone:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for recursive schedule")
	}

	ctrl.mu.Lock()
	defer ctrl.mu.Unlock()
	if len(ctrl.events) != 2 || ctrl.events[0] != "watch" || ctrl.events[1] != "due" {
		t.Fatalf("unexpected events: %v", ctrl.events)
	}
}

func TestPackageScheduleAndCloseIdempotency(t *testing.T) {
	// Exercise package-level Schedule and Close idempotency / post-close Schedule.
	done := make(chan struct{})
	Schedule(time.Now().Add(5*time.Millisecond), WakeFire(funcWaker(func() {
		close(done)
	})))
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for package-level Schedule")
	}

	s := NewScheduler()
	s.Close()
	s.Close()
	s.Schedule(time.Now(), WakeFire(funcWaker(func() {})))
}
