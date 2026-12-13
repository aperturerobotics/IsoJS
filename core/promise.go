package core

import (
	"sync"
)

// Promise provides a thread-safe single-assignment future for async host results.
type Promise[T any] struct {
	once sync.Once
	ch   chan T
}

// NewPromise allocates a new unsettled Promise.
func NewPromise[T any]() *Promise[T] {
	return &Promise[T]{ch: make(chan T, 1)}
}

// Resolve settles the promise with v. Subsequent calls are ignored.
func (p *Promise[T]) Resolve(v T) {
	p.once.Do(func() {
		p.ch <- v
		close(p.ch)
	})
}

// Wait returns a receive-only channel that yields the settled value.
func (p *Promise[T]) Wait() <-chan T {
	return p.ch
}
