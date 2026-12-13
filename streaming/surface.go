package streaming

import (
	"context"
	"sync/atomic"
)

// NamedMethod pairs a JavaScript property name with its HostFunction.
type NamedMethod struct {
	Name string
	Func *HostFunction
}

// Attached holds a reader object created by getReader() and the async HostFunction
// backing its closed promise.
type Attached struct {
	Reader HostValue
	Closed *HostFunction
}

// BodySurface exposes the methods and live accessors of Response.body.
type BodySurface struct {
	Locked      Getter
	Cancel      *HostFunction
	Attach      func() (*Attached, bool)
	Unsupported [3]NamedMethod
	Iterate     *HostFunction
}

// Surface holds all methods, live accessors, optional body surface, and suspend
// guard constructed when a StreamingResponse crosses into a program.
type Surface struct {
	Methods  []NamedMethod
	BodyUsed Getter
	Body     *BodySurface
	Held     *SuspendGuard
}

// Method looks up a response method by JavaScript name (e.g. "text", "clone").
func (s *Surface) Method(name string) *HostFunction {
	for _, m := range s.Methods {
		if m.Name == name {
			return m.Func
		}
	}
	return nil
}

// BuildSurface constructs the program-visible methods and live accessors for response.
func BuildSurface(response *StreamingResponse, epoch Epoch, label string) *Surface {
	// Ensure a valid epoch counter even when callers pass nil.
	if epoch == nil {
		epoch = &atomic.Uint64{}
	}

	// Register a suspend guard when the response carries a body stream.
	var held *SuspendGuard
	if response.body != nil {
		h := response.body
		h.mu.Lock()
		guard := NewSuspendGuard(label)
		if h.s.ended {
			guard.Release()
		} else {
			h.s.guards = append(h.s.guards, guard)
		}
		h.mu.Unlock()
		held = guard
	}

	// Build body-reading methods (text, json, bytes, arrayBuffer), unsupported methods, and clone.
	methods := buildResponseMethods(response, epoch, held)

	// Return a bodyless surface when the response has no stream (e.g. 204).
	if response.body == nil {
		return &Surface{
			Methods:  methods,
			BodyUsed: func() HostValue { return BoolValue(false) },
			Body:     nil,
			Held:     held,
		}
	}

	// Build live bodyUsed getter and ReadableStream body surface.
	handle := response.body
	bodyUsed := func() HostValue {
		// Observe pending epoch work before reading disturbed state.
		handle.mu.Lock()
		handle.s.observe(epoch.Load())
		used := handle.s.disturbed
		handle.mu.Unlock()
		return BoolValue(used)
	}
	return &Surface{
		Methods:  methods,
		BodyUsed: bodyUsed,
		Body:     buildBodySurface(handle, epoch, held),
		Held:     held,
	}
}

func buildResponseMethods(response *StreamingResponse, epoch Epoch, held *SuspendGuard) []NamedMethod {
	// Create async whole-body consumers: text, json, bytes, arrayBuffer.
	consumeSpecs := []struct {
		name string
		kind consumeKind
	}{
		{"text", consumeText},
		{"json", consumeJSON},
		{"bytes", consumeBytes},
		{"arrayBuffer", consumeArrayBuffer},
	}
	methods := make([]NamedMethod, 0, len(consumeSpecs)+3)
	for _, spec := range consumeSpecs {
		handle := response.body
		kind := spec.kind
		fn := newAsyncFunc("", 0, held, func(ctx context.Context, _ []HostValue) HostResult {
			if handle != nil {
				return handle.runOp(ctx, epoch, streamOp{kind: opConsume, consume: kind})
			}
			if kind == consumeJSON {
				return ErrResult(ErrorValue(NamedError("SyntaxError", "Unexpected end of JSON input")))
			}
			return consumeBody(kind, nil)
		})
		methods = append(methods, NamedMethod{Name: spec.name, Func: fn})
	}

	// Add unsupported Blob/FormData methods that reject with TypeError.
	for _, spec := range []struct{ key, msg string }{
		{"blob", "Response.blob()"},
		{"formData", "Response.formData()"},
	} {
		msg := spec.msg
		fn := newAsyncFunc("", 0, held, func(context.Context, []HostValue) HostResult {
			return ErrResult(unsupportedError(msg))
		})
		methods = append(methods, NamedMethod{Name: spec.key, Func: fn})
	}

	// Add synchronous clone() method that tees an undisturbed, unlocked body.
	template := response.Clone()
	cloneFn := newSyncFunc("", 0, held, func([]HostValue) HostResult {
		copyResp := template.Clone()
		if template.body != nil {
			h := template.body
			h.mu.Lock()
			h.s.observe(epoch.Load())
			half, errVal := h.s.tee()
			h.mu.Unlock()
			if errVal != nil {
				return ErrResult(*errVal)
			}
			copyResp.body = &streamHandle{s: half}
		}
		return OkResult(ResponseValue(copyResp))
	})
	methods = append(methods, NamedMethod{Name: "clone", Func: cloneFn})
	return methods
}

func buildBodySurface(handle *streamHandle, epoch Epoch, held *SuspendGuard) *BodySurface {
	// Live locked getter and stream-level cancel().
	isLocked := func() HostValue {
		// Observe pending epoch work before reading lock state.
		handle.mu.Lock()
		handle.s.observe(epoch.Load())
		locked := handle.s.hasReader
		handle.mu.Unlock()
		return BoolValue(locked)
	}
	cancelFn := newAsyncFunc("", 1, held, func(ctx context.Context, args []HostValue) HostResult {
		return handle.runOp(ctx, epoch, streamOp{kind: opCancelStream, reason: firstArg(args)})
	})

	// Attach implements getReader(): locks the stream and returns reader + closed.
	attachFn := func() (*Attached, bool) {
		// Lock the stream for a new reader and build its closed waiter.
		handle.mu.Lock()
		handle.s.observe(epoch.Load())
		readerID, errVal := handle.s.attach()
		handle.mu.Unlock()
		if errVal != nil {
			return nil, false
		}
		closedFn := newAsyncFunc("", 0, held, func(ctx context.Context, _ []HostValue) HostResult {
			handle.mu.Lock()
			handle.s.observe(epoch.Load())
			attached := handle.s.hasReader && handle.s.reader == readerID
			handle.mu.Unlock()
			return handle.waitClosed(ctx, readerID, attached)
		})
		return &Attached{
			Reader: buildReaderObject(handle, epoch, readerID, held),
			Closed: closedFn,
		}, true
	}

	// Build unsupported ReadableStream methods and Symbol.asyncIterator.
	unsupported := [3]NamedMethod{
		{Name: "tee", Func: newSyncFunc("", 0, held, func([]HostValue) HostResult {
			return ErrResult(unsupportedError("ReadableStream.tee()"))
		})},
		{Name: "pipeThrough", Func: newSyncFunc("", 0, held, func([]HostValue) HostResult {
			return ErrResult(unsupportedError("ReadableStream.pipeThrough()"))
		})},
		{Name: "pipeTo", Func: newAsyncFunc("", 0, held, func(context.Context, []HostValue) HostResult {
			return ErrResult(unsupportedError("ReadableStream.pipeTo()"))
		})},
	}

	iterateFn := buildAsyncIteratorFunc(handle, epoch, held)
	return &BodySurface{
		Locked:      isLocked,
		Cancel:      cancelFn,
		Attach:      attachFn,
		Unsupported: unsupported,
		Iterate:     iterateFn,
	}
}

func buildAsyncIteratorFunc(handle *streamHandle, epoch Epoch, held *SuspendGuard) *HostFunction {
	return newSyncFunc("", 0, held, func([]HostValue) HostResult {
		// Acquire a reader lock and register an iterator record.
		handle.mu.Lock()
		handle.s.observe(epoch.Load())
		readerID, errVal := handle.s.attach()
		if errVal != nil {
			handle.mu.Unlock()
			return ErrResult(*errVal)
		}
		iterID := handle.s.allocID()
		handle.s.iters[iterID] = &iterState{reader: readerID}
		handle.mu.Unlock()

		// Construct next() and return() async iterator methods.
		nextFn := newAsyncFunc("next", 0, held, func(ctx context.Context, _ []HostValue) HostResult {
			return handle.runOp(ctx, epoch, streamOp{kind: opNext, id: iterID})
		})
		returnFn := newAsyncFunc("return", 0, held, func(ctx context.Context, _ []HostValue) HostResult {
			return handle.runOp(ctx, epoch, streamOp{kind: opReturn, id: iterID})
		})
		return OkResult(ObjectValue(
			ObjectField{Key: "next", Value: FuncValue(nextFn)},
			ObjectField{Key: "return", Value: FuncValue(returnFn)},
		))
	})
}

func buildReaderObject(handle *streamHandle, epoch Epoch, readerID uint64, held *SuspendGuard) HostValue {
	// Construct read(), cancel(), and releaseLock() methods for an attached reader.
	readFn := newAsyncFunc("read", 0, held, func(ctx context.Context, _ []HostValue) HostResult {
		return handle.runOp(ctx, epoch, streamOp{kind: opRead, id: readerID})
	})
	cancelFn := newAsyncFunc("cancel", 1, held, func(ctx context.Context, args []HostValue) HostResult {
		return handle.runOp(ctx, epoch, streamOp{kind: opCancelReader, id: readerID, reason: firstArg(args)})
	})
	releaseFn := newSyncFunc("releaseLock", 0, held, func([]HostValue) HostResult {
		handle.mu.Lock()
		handle.s.observe(epoch.Load())
		handle.s.release(readerID)
		handle.mu.Unlock()
		return OkResult(UndefinedValue())
	})
	return ObjectValue(
		ObjectField{Key: "read", Value: FuncValue(readFn)},
		ObjectField{Key: "cancel", Value: FuncValue(cancelFn)},
		ObjectField{Key: "releaseLock", Value: FuncValue(releaseFn)},
	)
}

func firstArg(args []HostValue) HostValue {
	if len(args) == 0 {
		return UndefinedValue()
	}
	return args[0]
}
