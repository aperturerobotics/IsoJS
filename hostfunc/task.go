package hostfunc

import "context"

// Task is asynchronous work the run polls on its own thread. Poll returns
// the result and true once the work is done. Otherwise it returns false
// after arranging for wake to be called, from any goroutine, once polling
// again can make progress. The run polls a task once when it launches it,
// then again each time it was woken, before its next job.
type Task interface {
	// Poll advances the work, as described above.
	Poll(wake func()) (HostResult, bool)
}

// TaskHostFunc is the body of an asynchronous host function whose work
// starts at the call: it runs on the run's thread when the program calls the
// function and returns the task the run polls from launch on.
type TaskHostFunc func(args []HostValue) Task

// NewTaskHostFunction creates an asynchronous HostFunction whose body starts
// its work at the call, as a streaming response's methods do.
func NewTaskHostFunction(fn TaskHostFunc) *HostFunction {
	return &HostFunction{bodyKind: bodyTask, taskFn: fn}
}

// StartTask runs a task function's body with args; ok is false for any
// other function.
func (f *HostFunction) StartTask(args []HostValue) (Task, bool) {
	if f.bodyKind != bodyTask {
		return nil, false
	}
	return f.taskFn(args), true
}

// HasOwnName reports whether the function's name was set with Named, even
// to the empty name, rather than left to the program's label.
func (f *HostFunction) HasOwnName() bool { return f.ownName }

// awaitTask runs task t to its result on the calling goroutine, for a host
// that calls a task function as a plain asynchronous one.
func awaitTask(ctx context.Context, t Task) HostResult {
	woken := make(chan struct{}, 1)
	wake := func() {
		select {
		case woken <- struct{}{}:
		default:
		}
	}
	for {
		if r, done := t.Poll(wake); done {
			return r
		}
		select {
		case <-woken:
		case <-ctx.Done():
			return ErrResult(ErrorValue(NamedHostError("Error", ctx.Err().Error())))
		}
	}
}

// ReadyTask is a task already done with result r.
type ReadyTask HostResult

// Poll returns the result at once.
func (r ReadyTask) Poll(func()) (HostResult, bool) { return HostResult(r), true }
