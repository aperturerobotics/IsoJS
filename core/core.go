// Package core defines the shared runtime value, host function, error, HTTP streaming,
// and compilation types used across the standard library and mobile bindings.
package core

import (
	"context"
	"fmt"
	"time"

	"github.com/aperturerobotics/isojs/compiler"
)

// DefaultMaxSourceBytes is the default maximum source size accepted before
// compilation: the compiler's single default.
const DefaultMaxSourceBytes = compiler.DefaultMaxSourceBytes

// ThrownError wraps a thrown HostValue so it satisfies the Go error interface.
type ThrownError struct {
	// Value is the thrown value.
	Value HostValue
}

// Error formats the thrown value as a message.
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

// Now returns an already-settled Returned result.
func Now(v HostValue, err error) Returned {
	return Returned{Immediate: true, Value: v, Err: err}
}

// Pending returns an asynchronous Returned backed by ch.
func Pending(ch <-chan AsyncResult) Returned {
	return Returned{Immediate: false, Pending: ch}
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

// ClockProvider supplies wall-clock time and timezone offset to the runtime.
type ClockProvider interface {
	// NowMs returns the current wall clock time in milliseconds since the Unix
	// epoch.
	NowMs() (float64, error)
	// UTCOffsetMs returns the UTC offset in milliseconds and the zone name at
	// utcMs.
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
