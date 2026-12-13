// Package core defines the shared runtime value, host function, error, HTTP streaming,
// and compilation types used across the standard library and mobile bindings.
package core

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// DefaultMaxSourceBytes is the default maximum source size accepted before compilation.
const DefaultMaxSourceBytes = 8 * 1024 * 1024

// ThrownError wraps a thrown HostValue so it satisfies the Go error interface.
type ThrownError struct {
	Value HostValue
}

func (e *ThrownError) Error() string {
	if e.Value.Kind == KindError {
		if e.Value.ErrKind != "" {
			return fmt.Sprintf("%s: %s", e.Value.ErrKind, e.Value.ErrMsg)
		}
		return e.Value.ErrMsg
	}
	if e.Value.Kind == KindString {
		return e.Value.Str
	}
	return fmt.Sprintf("thrown value (%d)", e.Value.Kind)
}

// Throw returns a ThrownError carrying v.
func Throw(v HostValue) error {
	return &ThrownError{Value: v}
}

// Returned represents either an immediate host call result or an asynchronous one.
type Returned struct {
	Immediate bool
	Value     HostValue
	Err       error
	Pending   <-chan AsyncResult
}

// AsyncResult is delivered on Returned.Pending when an async host call finishes.
type AsyncResult struct {
	Value HostValue
	Err   error
}

// Now returns an already-settled Returned result.
func Now(v HostValue, err error) Returned {
	return Returned{Immediate: true, Value: v, Err: err}
}

// Pending returns an asynchronous Returned backed by ch.
func Pending(ch <-chan AsyncResult) Returned {
	return Returned{Immediate: false, Pending: ch}
}

// Await blocks until the Returned result is ready and returns its value or error.
func (r Returned) Await() (HostValue, error) {
	if r.Immediate {
		return r.Value, r.Err
	}
	res := <-r.Pending
	return res.Value, res.Err
}

// SuspendGuard prevents VM suspension while a host resource (such as an open stream
// or in-flight HTTP request) remains active.
type SuspendGuard struct {
	reason   string
	released atomic.Bool
}

// NewSuspendGuard creates an active suspend guard with the given reason.
func NewSuspendGuard(reason string) *SuspendGuard {
	return &SuspendGuard{reason: reason}
}

// Reason returns the human-readable description of why suspension is blocked.
func (g *SuspendGuard) Reason() string {
	if g == nil {
		return ""
	}
	return g.reason
}

// Release marks the guard as released so suspension is no longer blocked.
func (g *SuspendGuard) Release() {
	if g != nil {
		g.released.Store(true)
	}
}

// Released reports whether the guard has been released.
func (g *SuspendGuard) Released() bool {
	if g == nil {
		return true
	}
	return g.released.Load()
}

// HostFunction is a callable host function exposed to scripts.
type HostFunction struct {
	fn     func(args []HostValue) Returned
	guards []*SuspendGuard
}

// NewSyncHostFunction creates a synchronous HostFunction.
func NewSyncHostFunction(fn func(args []HostValue) (HostValue, error)) *HostFunction {
	return &HostFunction{
		fn: func(args []HostValue) Returned {
			v, err := fn(args)
			return Now(v, err)
		},
	}
}

// NewAsyncHostFunction creates a HostFunction that may return immediately or asynchronously.
func NewAsyncHostFunction(fn func(args []HostValue) Returned) *HostFunction {
	return &HostFunction{fn: fn}
}

// BlocksSuspend attaches a SuspendGuard to this function.
func (f *HostFunction) BlocksSuspend(guard *SuspendGuard) *HostFunction {
	f.guards = append(f.guards, guard)
	return f
}

// Guards returns the suspend guards attached to this function.
func (f *HostFunction) Guards() []*SuspendGuard {
	return f.guards
}

// Call invokes the host function and returns its Returned handle.
func (f *HostFunction) Call(args ...HostValue) Returned {
	return f.fn(args)
}

// CallAwait invokes the host function and waits for its completion.
func (f *HostFunction) CallAwait(args ...HostValue) (HostValue, error) {
	return f.fn(args).Await()
}

// ClockProvider supplies wall-clock time and timezone offset to the runtime.
type ClockProvider interface {
	NowMs() (float64, error)
	UTCOffsetMs(utcMs float64) (float64, string)
}

// SystemUTCOffsetMs returns the local machine's UTC offset in milliseconds and zone name.
func SystemUTCOffsetMs(utcMs float64) (float64, string) {
	t := time.UnixMilli(int64(utcMs))
	name, offsetSec := t.Zone()
	return float64(offsetSec) * 1000.0, name
}

// HttpBody streams response body chunks to a consumer.
type HttpBody interface {
	// NextChunk returns the next chunk of bytes, (nil, nil) on clean EOF,
	// or an error on stream failure.
	NextChunk(ctx context.Context) ([]byte, error)
	// Cancel stops reading the body and releases underlying resources.
	Cancel(reason HostValue)
}

// HeaderEntry is a single HTTP header name/value pair.
type HeaderEntry struct {
	Name  string
	Value string
}

// StreamingResponse carries HTTP response metadata and an optional streaming body.
type StreamingResponse struct {
	Status     uint16
	StatusText string
	Redirected bool
	URL        string
	Headers    []HeaderEntry
	Body       HttpBody
}

// NewStreamingResponse creates a StreamingResponse with the given status and optional body.
func NewStreamingResponse(status uint16, body HttpBody) *StreamingResponse {
	return &StreamingResponse{
		Status: status,
		Body:   body,
	}
}

// HasBody reports whether the response has a body stream.
func (r *StreamingResponse) HasBody() bool {
	return r.Body != nil
}

// Location holds a 1-based line and column number.
type Location struct {
	Line   uint32
	Column uint32
}

// CompileOptions configures module compilation.
type CompileOptions struct {
	TypeScript bool
	LineOffset uint32
}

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
