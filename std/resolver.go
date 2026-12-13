package std

// Resolver is the write half of a Promise.
type Resolver[T any] struct {
	slot *promiseSlot[T]
}

// Resolve delivers value to the associated Promise. Only the first call takes effect.
func (r Resolver[T]) Resolve(value T) {
	// Store the first value, close doneCh, and invoke any registered wakers outside the lock.
	r.slot.mu.Lock()
	if r.slot.ready {
		r.slot.mu.Unlock()
		return
	}
	r.slot.value = value
	r.slot.ready = true
	wakers := r.slot.wakers
	r.slot.wakers = nil
	close(r.slot.doneCh)
	r.slot.mu.Unlock()

	// Wake each registered waiter.
	for _, wake := range wakers {
		wake()
	}
}
