// Package std provides filesystem and HTTP scopes, secret handle sealing/revealing,
// and single-resolution blocking task promises.
package std

import "sync"

// Promise represents a value delivered once from another goroutine.
type Promise[T any] struct {
	slot *promiseSlot[T]
}

// Resolver is the write half of a Promise.
type Resolver[T any] struct {
	slot *promiseSlot[T]
}

type promiseSlot[T any] struct {
	mu     sync.Mutex
	ready  bool
	value  T
	doneCh chan struct{}
	wakers []func()
}

// NewPromise returns a linked (Resolver, Promise) pair.
func NewPromise[T any]() (Resolver[T], Promise[T]) {
	slot := &promiseSlot[T]{doneCh: make(chan struct{})}
	return Resolver[T]{slot: slot}, Promise[T]{slot: slot}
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

	for _, wake := range wakers {
		wake()
	}
}

// Poll checks whether the Promise has resolved. If not, wake (when non-nil) is invoked on resolution.
func (p Promise[T]) Poll(wake func()) (T, bool) {
	// Return the value immediately if ready, otherwise register the waker.
	var zero T
	p.slot.mu.Lock()
	defer p.slot.mu.Unlock()
	if p.slot.ready {
		return p.slot.value, true
	}
	if wake != nil {
		p.slot.wakers = append(p.slot.wakers, wake)
	}
	return zero, false
}

// Wait blocks until the Promise resolves and returns its value.
func (p Promise[T]) Wait() T {
	<-p.slot.doneCh
	p.slot.mu.Lock()
	defer p.slot.mu.Unlock()
	return p.slot.value
}

// Blocking runs work on a new goroutine and returns a Promise resolving to its result.
func Blocking[T any](work func() T) Promise[T] {
	resolver, promise := NewPromise[T]()
	go func() {
		resolver.Resolve(work())
	}()
	return promise
}
