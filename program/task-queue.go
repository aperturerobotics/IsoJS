package program

import (
	"sync"
)

// TaskQueue coordinates asynchronous host tasks and wakeups for a VM.
type TaskQueue struct {
	mu     sync.Mutex
	ready  []TaskResult
	wakeFn func()
}

// Enqueue adds a completed host task result and wakes any waiting driver.
func (q *TaskQueue) Enqueue(result TaskResult) {
	// Append the result under lock and invoke any registered wake callback outside the lock.
	q.mu.Lock()
	q.ready = append(q.ready, result)
	wake := q.wakeFn
	q.mu.Unlock()
	if wake != nil {
		wake()
	}
}

// PollReady drains and returns all currently ready task results.
func (q *TaskQueue) PollReady() []TaskResult {
	// Take the ready results under the lock and clear the queue.
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.ready) == 0 {
		return nil
	}
	out := q.ready
	q.ready = nil
	return out
}

// HasReady reports whether any settled task results are waiting to be polled.
func (q *TaskQueue) HasReady() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.ready) > 0
}

// SetParent sets the wake callback invoked when a task completes or a timer fires.
func (q *TaskQueue) SetParent(wake func()) {
	q.mu.Lock()
	q.wakeFn = wake
	q.mu.Unlock()
}

// ParentWaker returns the current wake callback, if any.
func (q *TaskQueue) ParentWaker() func() {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.wakeFn
}

// Clear removes all queued ready results and clears the wake callback.
func (q *TaskQueue) Clear() {
	q.mu.Lock()
	q.ready = nil
	q.wakeFn = nil
	q.mu.Unlock()
}
