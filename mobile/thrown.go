package mobile

import (
	"strings"
	"sync"

	"github.com/aperturerobotics/isojs/core"
)

// Thrown is what a call with an encoder threw, as the run's error names it. The language
// locates only the errors a host throws as located errors, which have no kind of their own:
// an encoder's failure is thrown as a located Error, so the run's error is at the call, then
// given its own kind there. The zero value is ready to use.
type Thrown struct {
	mu    sync.Mutex
	named *named
}

// Throw returns what the call throws for reject, and false for a RejectEnd, which is not thrown.
func (t *Thrown) Throw(reject Reject, label string) (core.HostValue, bool) {
	switch reject.Kind {
	case RejectThrow:
		return reject.Value, true
	case RejectEnd:
		return core.HostValue{}, false
	case RejectFunction:
		return t.Function(label, reject.Arg), true
	default:
		t.Named(reject.Failure.Kind, reject.Failure.Message)
		return core.LocatedError("Error", reject.Failure.Message), true
	}
}

// Named has the run's error take kind when it is the error of message thrown (a host
// function's own kind).
func (t *Thrown) Named(kind, message string) {
	t.mu.Lock()
	t.named = &named{message: message, kind: kind}
	t.mu.Unlock()
}

// Function returns the located TypeError for a function where none may go, in argument arg
// of the call label.
func (t *Thrown) Function(label string, arg int) core.HostValue {
	return core.LocatedError("TypeError", functionMessage(label, arg))
}

// Name gives err the recorded kind when it is the failure thrown: a Runtime error of kind
// ExecutionFailure whose reason holds the thrown message. The record is used up either way.
func (t *Thrown) Name(err *IsoJSError) {
	// Take the recorded name under the lock, then apply it to a runtime error that
	// holds the thrown message.
	t.mu.Lock()
	n := t.named
	t.named = nil
	t.mu.Unlock()
	if n == nil || err == nil {
		return
	}
	if err.Kind == ErrorRuntime && err.RuntimeKind == "ExecutionFailure" && strings.Contains(err.ReasonText, n.message) {
		err.RuntimeKind = n.kind
	}
}
