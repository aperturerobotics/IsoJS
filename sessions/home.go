package sessions

import (
	"sync"
)

// Home is the worker's handle back to the driving goroutine for running synchronous host
// callbacks and cooperatively polling host futures.
type Home struct {
	queue *homeQueue
}

// Run executes f on the driving goroutine and waits for its result.
// Returns (nil, false) if the run is being reclaimed or closed.
func (h *Home) Run(f func() any) (any, bool) {
	// Send a job that delivers its return value or closes reply on cancellation.
	reply := make(chan any, 1)
	var closeOnce sync.Once
	closeReply := func() { closeOnce.Do(func() { close(reply) }) }
	ok := h.queue.send(toHomeMsg{
		kind: toHomeJob,
		job: func() {
			defer closeReply()
			reply <- f()
		},
		cancel: closeReply,
	})
	if !ok {
		closeReply()
		return nil, false
	}
	val, received := <-reply
	return val, received
}

// BlockOn drives future cooperatively on the driving goroutine while the worker waits for
// its result. Returns (nil, false) if the run is reclaimed before the future completes.
func (h *Home) BlockOn(future Future) (any, bool) {
	// Wrap the future with a reply channel and hand it to the driving goroutine.
	reply := make(chan any, 1)
	adapter := &awaitAdapter{inner: future, reply: reply}
	if !h.queue.send(toHomeMsg{kind: toHomeAwait, future: adapter}) {
		adapter.Cancel()
		return nil, false
	}
	val, received := <-reply
	return val, received
}
