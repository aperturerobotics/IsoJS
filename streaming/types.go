// Package streaming implements streaming HTTP responses handed from the host
// to a program, including ReadableStream locking, teeing for Response.clone(),
// async iteration, suspend guards, and JSON body decoding.
package streaming

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
)

// Epoch counts the points where queued host calls start: a new job, or the end
// of a synchronous extension call.
type Epoch = *atomic.Uint64

// Getter is the live accessor function of a host property such as bodyUsed or locked.
type Getter = func() HostValue

// HostError represents a named JavaScript error such as TypeError or SyntaxError.
type HostError struct {
	Name    string
	Message string
}

// Error implements the error interface.
func (e *HostError) Error() string {
	return e.Name + ": " + e.Message
}

// NamedError constructs a HostError with the given constructor name and message.
func NamedError(name, message string) *HostError {
	return &HostError{Name: name, Message: message}
}

// ValueKind discriminates the payload of a HostValue.
type ValueKind uint8

const (
	KindUndefined ValueKind = iota
	KindNull
	KindBool
	KindNumber
	KindString
	KindBytes
	KindArray
	KindObject
	KindError
	KindFunction
	KindResponse
)

// ObjectField is an ordered key-value pair on a HostValue object.
type ObjectField struct {
	Key   string
	Value HostValue
}

// HostValue is a host-side value exchanged with the program across streaming APIs.
type HostValue struct {
	Kind     ValueKind
	Bool     bool
	Number   float64
	Str      string
	Bytes    []byte
	Array    []HostValue
	Object   []ObjectField
	Err      *HostError
	Func     *HostFunction
	Response *StreamingResponse
}

// UndefinedValue returns an undefined HostValue.
func UndefinedValue() HostValue { return HostValue{Kind: KindUndefined} }

// NullValue returns a null HostValue.
func NullValue() HostValue { return HostValue{Kind: KindNull} }

// BoolValue returns a boolean HostValue.
func BoolValue(b bool) HostValue { return HostValue{Kind: KindBool, Bool: b} }

// NumberValue returns a numeric HostValue.
func NumberValue(n float64) HostValue { return HostValue{Kind: KindNumber, Number: n} }

// StringValue returns a string HostValue.
func StringValue(s string) HostValue { return HostValue{Kind: KindString, Str: s} }

// BytesValue returns a byte-slice HostValue.
func BytesValue(b []byte) HostValue { return HostValue{Kind: KindBytes, Bytes: b} }

// ArrayValue returns an array HostValue.
func ArrayValue(items []HostValue) HostValue { return HostValue{Kind: KindArray, Array: items} }

// ObjectValue returns an object HostValue with ordered fields.
func ObjectValue(fields ...ObjectField) HostValue {
	return HostValue{Kind: KindObject, Object: fields}
}

// ErrorValue returns an error HostValue.
func ErrorValue(err *HostError) HostValue { return HostValue{Kind: KindError, Err: err} }

// FuncValue returns a function HostValue.
func FuncValue(fn *HostFunction) HostValue { return HostValue{Kind: KindFunction, Func: fn} }

// ResponseValue returns a streaming response HostValue.
func ResponseValue(resp *StreamingResponse) HostValue {
	return HostValue{Kind: KindResponse, Response: resp}
}

// Field looks up a property by key on an object HostValue.
func (v HostValue) Field(key string) (HostValue, bool) {
	if v.Kind != KindObject {
		return UndefinedValue(), false
	}
	for _, f := range v.Object {
		if f.Key == key {
			return f.Value, true
		}
	}
	return UndefinedValue(), false
}

// HostResult represents either a resolved HostValue or a rejected HostValue error.
type HostResult struct {
	Value HostValue
	Err   *HostValue
}

// OkResult wraps a fulfilled HostValue.
func OkResult(v HostValue) HostResult { return HostResult{Value: v} }

// ErrResult wraps a rejected HostValue reason.
func ErrResult(reason HostValue) HostResult { return HostResult{Err: &reason} }

// IsErr reports whether the result is a rejection.
func (r HostResult) IsErr() bool { return r.Err != nil }

// SuspendGuard blocks VM suspension while a streaming body can still deliver data.
type SuspendGuard struct {
	Label    string
	released atomic.Bool
}

// NewSuspendGuard creates an active SuspendGuard with the given diagnostic label.
func NewSuspendGuard(label string) *SuspendGuard {
	return &SuspendGuard{Label: label}
}

// Release marks the guard released so suspension is no longer blocked.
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

// HostFunction wraps a synchronous or asynchronous host callback exposed to the program.
type HostFunction struct {
	Name    string
	Arity   int
	IsAsync bool
	Held    *SuspendGuard
	syncFn  func(args []HostValue) HostResult
	asyncFn func(ctx context.Context, args []HostValue) HostResult
}

// Call invokes a synchronous or asynchronous HostFunction with ctx and args.
func (f *HostFunction) Call(ctx context.Context, args ...HostValue) HostResult {
	if f.IsAsync {
		return f.asyncFn(ctx, args)
	}
	return f.syncFn(args)
}

func newSyncFunc(name string, arity int, held *SuspendGuard, fn func(args []HostValue) HostResult) *HostFunction {
	return &HostFunction{Name: name, Arity: arity, Held: held, syncFn: fn}
}

func newAsyncFunc(name string, arity int, held *SuspendGuard, fn func(ctx context.Context, args []HostValue) HostResult) *HostFunction {
	return &HostFunction{Name: name, Arity: arity, IsAsync: true, Held: held, asyncFn: fn}
}

// HttpBody supplies chunks of a streaming HTTP response body to the program.
type HttpBody interface {
	// NextChunk returns the next chunk of bytes. Returning (nil, false, nil)
	// signals clean end-of-stream; returning a non-nil errReason signals a
	// stream error exposed to the program.
	NextChunk(ctx context.Context) (chunk []byte, ok bool, errReason *HostValue)

	// Cancel notifies the body that the program cancelled it with reason.
	// No further chunks will be read after Cancel.
	Cancel(reason HostValue)
}

// Header is a single HTTP header name/value pair.
type Header struct {
	Name  string
	Value string
}

// StreamingResponse is a live HTTP response whose body the host streams for as
// long as the program holds it. Shallow clones share the underlying stream handle.
type StreamingResponse struct {
	ResponseType string
	URL          string
	Status       uint16
	StatusText   string
	Headers      []Header
	Redirected   bool
	body         *streamHandle
}

type streamHandle struct {
	mu sync.Mutex
	s  *stream
}

// New constructs a StreamingResponse with the given HTTP status and optional body.
// A nil body represents a bodyless response such as HTTP 204.
func New(status uint16, body HttpBody) *StreamingResponse {
	// Wrap non-nil bodies in a synchronized stream handle.
	var handle *streamHandle
	if body != nil {
		handle = &streamHandle{s: newStream(body)}
	}
	return &StreamingResponse{
		ResponseType: "default",
		Status:       status,
		body:         handle,
	}
}

// WithType sets the response type and returns r for chaining.
func (r *StreamingResponse) WithType(responseType string) *StreamingResponse {
	r.ResponseType = responseType
	return r
}

// WithURL sets the response URL and returns r for chaining.
func (r *StreamingResponse) WithURL(url string) *StreamingResponse {
	r.URL = url
	return r
}

// WithStatusText sets the HTTP status text and returns r for chaining.
func (r *StreamingResponse) WithStatusText(text string) *StreamingResponse {
	r.StatusText = text
	return r
}

// WithHeader appends a header pair and returns r for chaining.
func (r *StreamingResponse) WithHeader(name, value string) *StreamingResponse {
	r.Headers = append(r.Headers, Header{Name: name, Value: value})
	return r
}

// WithRedirected sets the redirected flag and returns r for chaining.
func (r *StreamingResponse) WithRedirected(redirected bool) *StreamingResponse {
	r.Redirected = redirected
	return r
}

// Ok reports whether the HTTP status code is in the 2xx range [200, 299].
func (r *StreamingResponse) Ok() bool {
	return r.Status >= 200 && r.Status < 300
}

// HasBody reports whether the response has an attached body stream.
func (r *StreamingResponse) HasBody() bool {
	return r.body != nil
}

// Clone returns a copy of r's metadata sharing the same underlying body handle.
func (r *StreamingResponse) Clone() *StreamingResponse {
	// Copy headers slice so mutations on the copy do not alias the original.
	headers := make([]Header, len(r.Headers))
	copy(headers, r.Headers)
	return &StreamingResponse{
		ResponseType: r.ResponseType,
		URL:          r.URL,
		Status:       r.Status,
		StatusText:   r.StatusText,
		Headers:      headers,
		Redirected:   r.Redirected,
		body:         r.body,
	}
}

// String formats a concise debug representation of the response.
func (r *StreamingResponse) String() string {
	return fmt.Sprintf("StreamingResponse(%d %q)", r.Status, r.URL)
}
