package mobile

import (
	"sync"
)

// FetchCompletion receives the single outcome of a FetchTransport.Start call.
// Calls after the first Succeed or Fail are ignored.
type FetchCompletion struct {
	once sync.Once
	ch   chan fetchOutcome
}

// NewFetchCompletion creates a FetchCompletion wired to an internal single-slot channel.
func NewFetchCompletion() *FetchCompletion {
	return &FetchCompletion{ch: make(chan fetchOutcome, 1)}
}

// Succeed delivers a successful FetchResponse.
func (c *FetchCompletion) Succeed(response FetchResponse) {
	c.once.Do(func() {
		c.ch <- fetchOutcome{response: response}
	})
}

// Fail delivers a transport-level failure message.
func (c *FetchCompletion) Fail(message string) {
	c.once.Do(func() {
		c.ch <- fetchOutcome{errMsg: message, failed: true}
	})
}
