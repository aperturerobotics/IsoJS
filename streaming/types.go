// Package streaming implements streaming HTTP responses handed from the host
// to a program, including ReadableStream locking, teeing for Response.clone(),
// async iteration, suspend guards, and JSON body decoding.
package streaming

import (
	"context"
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
	// Name is the error constructor name.
	Name string
	// Message is the error message.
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
	// KindUndefined is the undefined value.
	KindUndefined ValueKind = iota
	// KindNull is the null value.
	KindNull
	// KindBool is a boolean.
	KindBool
	// KindNumber is a number.
	KindNumber
	// KindString is a string.
	KindString
	// KindBytes is a byte buffer.
	KindBytes
	// KindArray is an array.
	KindArray
	// KindObject is an object.
	KindObject
	// KindError is an error.
	KindError
	// KindFunction is a function.
	KindFunction
	// KindResponse is a streaming response.
	KindResponse
)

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

// OkResult wraps a fulfilled HostValue.
func OkResult(v HostValue) HostResult { return HostResult{Value: v} }

// ErrResult wraps a rejected HostValue reason.
func ErrResult(reason HostValue) HostResult { return HostResult{Err: &reason} }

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
