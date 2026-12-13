package exec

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
	// Treat a missing future as still pending.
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

	// Create the waker that queues this slot when it is woken.
	t.nextGen++
	gen := t.nextGen
	waker := &taskWaker{
		entry:  readyEntry{index: index, gen: gen},
		shared: &t.shared,
	}

	// Poll the future once, on its home context when it has one.
	var res Poll[T]
	ran := true
	if home == nil {
		res = future.Poll(NewContext(waker))
	} else {
		ran = home.Run(func() {
			res = future.Poll(NewContext(waker))
		})
	}

	// Release the slot when the home refused the poll or the future finished.
	if !ran {
		cancelFuture(future)
		t.free = append(t.free, index)
		return Pending[T]()
	}
	if res.Ready {
		t.free = append(t.free, index)
		return res
	}

	// Store the unfinished future in its slot and report it as pending.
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
	// Take the ready queue under the lock and clear the queued set.
	t.shared.mu.Lock()
	ready := t.shared.ready
	t.shared.ready = nil
	clear(t.shared.queued)
	t.shared.mu.Unlock()

	// Return early when no task was woken.
	if len(ready) == 0 {
		return nil
	}

	// Poll each woken task once, releasing the slots of finished tasks.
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
	// Cancel and drop every live future.
	for i, s := range t.slots {
		if s != nil {
			cancelFuture(s.future)
			t.slots[i] = nil
		}
	}
	t.slots = nil
	t.free = nil
	t.live = 0

	// Drop the pending wakeups of the cleared tasks.
	t.shared.mu.Lock()
	t.shared.ready = nil
	clear(t.shared.queued)
	t.shared.mu.Unlock()
}
