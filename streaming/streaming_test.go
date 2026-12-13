package streaming

import (
	"context"
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type sliceBody struct {
	mu           sync.Mutex
	chunks       [][]byte
	errReason    *HostValue
	cancelled    bool
	cancelReason HostValue
}

func (b *sliceBody) NextChunk(context.Context) ([]byte, bool, *HostValue) {
	// Pop the next queued chunk or return the configured terminal state.
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.chunks) > 0 {
		c := b.chunks[0]
		b.chunks = b.chunks[1:]
		return c, true, nil
	}
	if b.errReason != nil {
		e := *b.errReason
		return nil, false, &e
	}
	return nil, false, nil
}

func (b *sliceBody) Cancel(reason HostValue) {
	// Record cancellation and reason for test assertions.
	b.mu.Lock()
	defer b.mu.Unlock()
	b.cancelled = true
	b.cancelReason = reason
}

func TestStreamingResponseBuildersAndBodyless(t *testing.T) {
	// Verify builder methods, status range, and debug string formatting.
	resp := New(204, nil).
		WithType("basic").
		WithURL("https://example.test/empty").
		WithStatusText("No Content").
		WithHeader("x-test", "1").
		WithRedirected(true)

	if !resp.Ok() || resp.HasBody() {
		t.Fatalf("Ok=%v HasBody=%v, want true/false", resp.Ok(), resp.HasBody())
	}
	if resp.ResponseType != "basic" || resp.StatusText != "No Content" || !resp.Redirected || len(resp.Headers) != 1 {
		t.Fatalf("unexpected metadata: %+v", resp)
	}
	if got := resp.String(); got != "StreamingResponse(204 \"https://example.test/empty\")" {
		t.Fatalf("String() = %q", got)
	}
	if New(404, nil).Ok() {
		t.Fatalf("status 404 should not be Ok")
	}

	// Bodyless response returns empty text/bytes and SyntaxError on json().
	surf := BuildSurface(resp, &atomic.Uint64{}, "test")
	if surf.Body != nil || surf.BodyUsed().Bool {
		t.Fatalf("bodyless surface should have nil Body and bodyUsed=false")
	}
	ctx := context.Background()
	if res := surf.Method("text").Call(ctx); res.IsErr() || res.Value.Str != "" {
		t.Fatalf("bodyless text() = %+v", res)
	}
	if res := surf.Method("json").Call(ctx); !res.IsErr() || res.Err.Err.Name != "SyntaxError" {
		t.Fatalf("bodyless json() = %+v, want SyntaxError", res)
	}
	if res := surf.Method("blob").Call(ctx); !res.IsErr() || res.Err.Err.Name != "TypeError" {
		t.Fatalf("blob() = %+v, want TypeError", res)
	}
}

func TestConsumeTextAndSuspendGuard(t *testing.T) {
	// UTF-8 BOM is stripped and invalid bytes are replaced; SuspendGuard releases on end.
	body := &sliceBody{chunks: [][]byte{
		{0xEF, 0xBB, 0xBF, 'h', 'i', ' '},
		{0xFF, '!'},
	}}
	resp := New(200, body)
	surf := BuildSurface(resp, &atomic.Uint64{}, "fetch")
	if surf.Held.Released() {
		t.Fatalf("guard should be active before body ends")
	}

	ctx := context.Background()
	res := surf.Method("text").Call(ctx)
	if res.IsErr() || res.Value.Str != "hi \uFFFD!" {
		t.Fatalf("text() = %+v, want hi \\uFFFD!", res)
	}
	if !surf.BodyUsed().Bool || !surf.Held.Released() {
		t.Fatalf("expected bodyUsed=true and guard released after text()")
	}

	// Second consume rejects with "Body already used".
	res2 := surf.Method("bytes").Call(ctx)
	if !res2.IsErr() || res2.Err.Err.Message != "Body already used" {
		t.Fatalf("second consume = %+v, want Body already used", res2)
	}
}

func TestReaderLockReleaseAndClosed(t *testing.T) {
	// Attach a reader, read one chunk, then release while readable.
	body := &sliceBody{chunks: [][]byte{[]byte("one"), []byte("two")}}
	resp := New(200, body)
	surf := BuildSurface(resp, &atomic.Uint64{}, "reader-test")
	ctx := context.Background()

	attached, ok := surf.Body.Attach()
	if !ok {
		t.Fatalf("Attach failed")
	}
	if !surf.Body.Locked().Bool {
		t.Fatalf("stream should be locked after Attach")
	}
	if _, ok2 := surf.Body.Attach(); ok2 {
		t.Fatalf("second Attach should fail while locked")
	}

	// Read first chunk via reader.read().
	readFn, _ := attached.Reader.Field("read")
	step1 := readFn.Func.Call(ctx)
	if step1.IsErr() {
		t.Fatalf("read 1 failed: %+v", step1)
	}
	val1, _ := step1.Value.Field("value")
	done1, _ := step1.Value.Field("done")
	if string(val1.Bytes) != "one" || done1.Bool {
		t.Fatalf("read 1 = (%q, %v), want (one, false)", string(val1.Bytes), done1.Bool)
	}

	// Release lock while readable: reader.closed must reject with Reader released.
	releaseFn, _ := attached.Reader.Field("releaseLock")
	releaseFn.Func.Call(ctx)
	if surf.Body.Locked().Bool {
		t.Fatalf("stream should be unlocked after releaseLock")
	}
	closedRes := attached.Closed.Call(ctx)
	if !closedRes.IsErr() || closedRes.Err.Err.Message != "Invalid state: Reader released" {
		t.Fatalf("closed after open release = %+v", closedRes)
	}

	// Attach a new reader and drain to EOF; its closed promise resolves cleanly.
	attached2, ok := surf.Body.Attach()
	if !ok {
		t.Fatalf("re-attach failed")
	}
	readFn2, _ := attached2.Reader.Field("read")
	readFn2.Func.Call(ctx)
	eofStep := readFn2.Func.Call(ctx)
	eofDone, _ := eofStep.Value.Field("done")
	if !eofDone.Bool {
		t.Fatalf("expected EOF done=true")
	}
	if c := attached2.Closed.Call(ctx); c.IsErr() {
		t.Fatalf("closed after EOF failed: %+v", c)
	}
}

func TestCloneTeeAndCancelSemantics(t *testing.T) {
	// Cloning an undisturbed response tees chunks independently to both halves.
	body := &sliceBody{chunks: [][]byte{[]byte("alpha-"), []byte("beta")}}
	resp := New(200, body)
	epoch := &atomic.Uint64{}
	surf1 := BuildSurface(resp, epoch, "orig")
	ctx := context.Background()

	clonedRes := surf1.Method("clone").Call(ctx)
	if clonedRes.IsErr() {
		t.Fatalf("clone() failed: %+v", clonedRes)
	}
	surf2 := BuildSurface(clonedRes.Value.Response, epoch, "clone")

	// Read both halves concurrently to exercise teeState synchronization under -race.
	var wg sync.WaitGroup
	var out1, out2 HostResult
	wg.Add(2)
	go func() {
		defer wg.Done()
		out1 = surf1.Method("text").Call(ctx)
	}()
	go func() {
		defer wg.Done()
		out2 = surf2.Method("text").Call(ctx)
	}()
	wg.Wait()

	if out1.IsErr() || out1.Value.Str != "alpha-beta" {
		t.Fatalf("orig text() = %+v, want alpha-beta", out1)
	}
	if out2.IsErr() || out2.Value.Str != "alpha-beta" {
		t.Fatalf("clone text() = %+v, want alpha-beta", out2)
	}

	// Cloning a disturbed response fails with TypeError.
	if failClone := surf1.Method("clone").Call(ctx); !failClone.IsErr() || failClone.Err.Err.Message != "Body is disturbed or locked" {
		t.Fatalf("clone after consume = %+v", failClone)
	}

	// Cancelling only one teed half does not cancel the source; cancelling both does.
	body2 := &sliceBody{chunks: [][]byte{[]byte("x")}}
	r2 := New(200, body2)
	sA := BuildSurface(r2, epoch, "a")
	sB := BuildSurface(sA.Method("clone").Call(ctx).Value.Response, epoch, "b")

	sA.Body.Cancel.Call(ctx, StringValue("stop-a"))
	if body2.cancelled {
		t.Fatalf("source should not cancel until both halves cancel")
	}
	sB.Body.Cancel.Call(ctx, StringValue("stop-b"))
	if !body2.cancelled || body2.cancelReason.Str != "stop-b" {
		t.Fatalf("source should cancel once both halves cancel: cancelled=%v reason=%+v", body2.cancelled, body2.cancelReason)
	}
}

func TestAsyncIteratorNextAndReturn(t *testing.T) {
	// Verify Symbol.asyncIterator reads a chunk and return() cancels + unlocks.
	body := &sliceBody{chunks: [][]byte{[]byte("chunk1"), []byte("chunk2")}}
	resp := New(200, body)
	surf := BuildSurface(resp, &atomic.Uint64{}, "iter")
	ctx := context.Background()

	iterRes := surf.Body.Iterate.Call(ctx)
	if iterRes.IsErr() {
		t.Fatalf("Iterate failed: %+v", iterRes)
	}
	nextFn, _ := iterRes.Value.Field("next")
	retFn, _ := iterRes.Value.Field("return")

	s1 := nextFn.Func.Call(ctx)
	v1, _ := s1.Value.Field("value")
	if string(v1.Bytes) != "chunk1" {
		t.Fatalf("first next = %q, want chunk1", string(v1.Bytes))
	}

	r1 := retFn.Func.Call(ctx)
	d1, _ := r1.Value.Field("done")
	if r1.IsErr() || !d1.Bool || surf.Body.Locked().Bool || !body.cancelled {
		t.Fatalf("return() did not cancel and unlock: res=%+v locked=%v cancelled=%v", r1, surf.Body.Locked().Bool, body.cancelled)
	}
}

func TestParseJSONAndDiagnostics(t *testing.T) {
	// Valid JSON with duplicate object keys (last wins, preserving order) and surrogate pair.
	res := ParseJSON("{\"a\":1,\"b\":\"\\uD83D\\uDE00\",\"a\":2,\"arr\":[true,false,null,-3.5e1]}")
	if res.IsErr() {
		t.Fatalf("ParseJSON failed: %+v", res)
	}
	aVal, _ := res.Value.Field("a")
	bVal, _ := res.Value.Field("b")
	if aVal.Number != 2 || bVal.Str != "😀" || len(res.Value.Object) != 3 {
		t.Fatalf("unexpected parsed object: %+v", res.Value)
	}

	// Specific host-compatible SyntaxError diagnostics.
	cases := []struct {
		input string
		want  string
	}{
		{"", "JSON Parse error: Unexpected EOF"},
		{"'hi'", "JSON Parse error: Single quotes (') are not allowed in JSON"},
		{"[1,]", "JSON Parse error: Unexpected comma at the end of array expression"},
		{"{\"a\" 1}", "JSON Parse error: Expected ':' before value in object property definition"},
		{"{\"a\":1, 2:3}", "JSON Parse error: Property name must be a string literal"},
		{"\"abc", "JSON Parse error: Unterminated string"},
		{"\"\\u123\"", "JSON Parse error: \\u must be followed by 4 hex digits"},
		{"1.", "JSON Parse error: Invalid digits after decimal point"},
		{"true false", "JSON Parse error: Unable to parse JSON string"},
	}
	for _, tc := range cases {
		if got := JSONParseError(tc.input); got != tc.want {
			t.Errorf("JSONParseError(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

// blockingBody blocks NextChunk until release is closed or ctx is done.
type blockingBody struct {
	entered chan struct{}
	release chan struct{}
	once    sync.Once
	mu      sync.Mutex
	chunk   []byte
}

func newBlockingBody(chunk []byte) *blockingBody {
	return &blockingBody{entered: make(chan struct{}), release: make(chan struct{}), chunk: chunk}
}

func (b *blockingBody) NextChunk(ctx context.Context) ([]byte, bool, *HostValue) {
	b.once.Do(func() { close(b.entered) })
	select {
	case <-b.release:
	case <-ctx.Done():
		e := typeError(ctx.Err().Error())
		return nil, false, &e
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.chunk != nil {
		c := b.chunk
		b.chunk = nil
		return c, true, nil
	}
	return nil, false, nil
}

func (b *blockingBody) Cancel(HostValue) {}

func errMessage(t *testing.T, res HostResult) string {
	t.Helper()
	if !res.IsErr() || res.Err.Kind != KindError || res.Err.Err == nil {
		t.Fatalf("expected error result, got %+v", res)
	}
	return res.Err.Err.Message
}

func TestHostValueHelpers(t *testing.T) {
	// HostError.Error formats name and message.
	if got := NamedError("TypeError", "boom").Error(); got != "TypeError: boom" {
		t.Errorf("HostError.Error() = %q", got)
	}

	// Field misses on objects and on non-object values.
	obj := ObjectValue(ObjectField{Key: "a", Value: NumberValue(1)})
	if v, ok := obj.Field("missing"); ok || v.Kind != KindUndefined {
		t.Errorf("Field(missing) = (%+v, %v), want (undefined, false)", v, ok)
	}
	if v, ok := StringValue("x").Field("a"); ok || v.Kind != KindUndefined {
		t.Errorf("Field on non-object = (%+v, %v), want (undefined, false)", v, ok)
	}
	if v, ok := obj.Field("a"); !ok || v.Number != 1 {
		t.Errorf("Field(a) = (%+v, %v)", v, ok)
	}

	// Constructors set the expected kinds.
	for _, tc := range []struct {
		v    HostValue
		kind ValueKind
	}{
		{UndefinedValue(), KindUndefined}, {NullValue(), KindNull}, {BoolValue(true), KindBool},
		{NumberValue(1), KindNumber}, {StringValue("s"), KindString}, {BytesValue(nil), KindBytes},
		{ArrayValue(nil), KindArray}, {ObjectValue(), KindObject}, {ErrorValue(nil), KindError},
		{FuncValue(nil), KindFunction}, {ResponseValue(nil), KindResponse},
	} {
		if tc.v.Kind != tc.kind {
			t.Errorf("constructor kind = %d, want %d", tc.v.Kind, tc.kind)
		}
	}

	// SuspendGuard: nil is released, a new guard is active, Release flips it.
	var nilGuard *SuspendGuard
	nilGuard.Release()
	if !nilGuard.Released() {
		t.Errorf("nil guard should report Released")
	}
	g := NewSuspendGuard("g")
	if g.Released() {
		t.Errorf("new guard should be active")
	}
	g.Release()
	if !g.Released() {
		t.Errorf("guard should be released after Release")
	}

	// Surface.Method miss returns nil.
	surf := BuildSurface(New(200, nil), nil, "nil-epoch")
	if surf.Method("nope") != nil {
		t.Errorf("Method(nope) should return nil")
	}
	if surf.Held != nil {
		t.Errorf("bodyless surface should have no guard")
	}

	// Bodyless clone succeeds and stays bodyless.
	res := surf.Method("clone").Call(context.Background())
	if res.IsErr() || res.Value.Response.HasBody() {
		t.Errorf("bodyless clone = %+v", res)
	}
}

func TestConsumeBodyKinds(t *testing.T) {
	ctx := context.Background()
	for _, name := range []string{"bytes", "arrayBuffer"} {
		surf := BuildSurface(New(200, &sliceBody{chunks: [][]byte{{1, 2}, {3}}}), &atomic.Uint64{}, name)
		res := surf.Method(name).Call(ctx)
		if res.IsErr() || res.Value.Kind != KindBytes || string(res.Value.Bytes) != "\x01\x02\x03" {
			t.Errorf("%s() = %+v", name, res)
		}
	}

	// Bodyless bytes/arrayBuffer produce empty bytes.
	empty := BuildSurface(New(204, nil), nil, "empty")
	if res := empty.Method("arrayBuffer").Call(ctx); res.IsErr() || res.Value.Kind != KindBytes || len(res.Value.Bytes) != 0 {
		t.Errorf("bodyless arrayBuffer() = %+v", res)
	}
	if res := empty.Method("formData").Call(ctx); !res.IsErr() {
		t.Errorf("formData() should reject")
	}

	// Valid JSON body split across chunks.
	surf := BuildSurface(New(200, &sliceBody{chunks: [][]byte{[]byte("{\"k\":"), []byte("[1,2]}")}}), &atomic.Uint64{}, "json")
	res := surf.Method("json").Call(ctx)
	if res.IsErr() {
		t.Fatalf("json() failed: %+v", res)
	}
	if k, ok := res.Value.Field("k"); !ok || len(k.Array) != 2 || k.Array[1].Number != 2 {
		t.Errorf("json() value = %+v", res.Value)
	}

	// Invalid JSON body rejects with SyntaxError.
	surf = BuildSurface(New(200, &sliceBody{chunks: [][]byte{[]byte("{bad")}}), &atomic.Uint64{}, "badjson")
	res = surf.Method("json").Call(ctx)
	if !res.IsErr() || res.Err.Err.Name != "SyntaxError" {
		t.Errorf("invalid json() = %+v, want SyntaxError", res)
	}

	// Unknown consume kind falls back to bytes.
	if r := consumeBody(consumeKind(99), []byte("z")); r.IsErr() || string(r.Value.Bytes) != "z" {
		t.Errorf("consumeBody(default) = %+v", r)
	}

	// endedBody is a no-op placeholder.
	var eb endedBody
	eb.Cancel(UndefinedValue())
	if c, ok, e := eb.NextChunk(ctx); c != nil || ok || e != nil {
		t.Errorf("endedBody.NextChunk = (%v, %v, %v)", c, ok, e)
	}
}

func TestConsumeWhileLockedAndErrored(t *testing.T) {
	ctx := context.Background()

	// Consuming a locked body rejects with the locked error.
	surf := BuildSurface(New(200, &sliceBody{chunks: [][]byte{[]byte("a")}}), &atomic.Uint64{}, "locked")
	if _, ok := surf.Body.Attach(); !ok {
		t.Fatalf("Attach failed")
	}
	if msg := errMessage(t, surf.Method("text").Call(ctx)); msg != "Invalid state: ReadableStream is locked" {
		t.Errorf("text() while locked = %q", msg)
	}
	if msg := errMessage(t, surf.Body.Cancel.Call(ctx)); msg != "Invalid state: ReadableStream is locked" {
		t.Errorf("body.cancel() while locked = %q", msg)
	}
	if res := surf.Body.Iterate.Call(ctx); !res.IsErr() {
		t.Errorf("Iterate while locked should fail")
	}
	if res := surf.Method("clone").Call(ctx); !res.IsErr() {
		t.Errorf("clone while locked should fail")
	}

	// Errored stream propagates the error to consumers.
	boom := ErrorValue(NamedError("TypeError", "network down"))
	surf = BuildSurface(New(200, &sliceBody{chunks: [][]byte{[]byte("x")}, errReason: &boom}), &atomic.Uint64{}, "err")
	if msg := errMessage(t, surf.Method("text").Call(ctx)); msg != "network down" {
		t.Errorf("text() on errored stream = %q", msg)
	}
	if !surf.Held.Released() {
		t.Errorf("guard should be released after errored consume")
	}

	// Errored stream propagates through reader.read, closed, and cancel.
	surf = BuildSurface(New(200, &sliceBody{errReason: &boom}), &atomic.Uint64{}, "err-reader")
	att, ok := surf.Body.Attach()
	if !ok {
		t.Fatalf("Attach failed")
	}
	readFn, _ := att.Reader.Field("read")
	cancelFn, _ := att.Reader.Field("cancel")
	if msg := errMessage(t, readFn.Func.Call(ctx)); msg != "network down" {
		t.Errorf("first read = %q", msg)
	}
	if msg := errMessage(t, readFn.Func.Call(ctx)); msg != "network down" {
		t.Errorf("second read (flowErrored) = %q", msg)
	}
	if msg := errMessage(t, att.Closed.Call(ctx)); msg != "network down" {
		t.Errorf("closed on errored stream = %q", msg)
	}
	if msg := errMessage(t, cancelFn.Func.Call(ctx, StringValue("why"))); msg != "network down" {
		t.Errorf("reader.cancel on errored stream = %q", msg)
	}

	// Errored source propagates to both teed halves.
	src := &sliceBody{errReason: &boom}
	sA := BuildSurface(New(200, src), &atomic.Uint64{}, "tee-a")
	sB := BuildSurface(sA.Method("clone").Call(ctx).Value.Response, &atomic.Uint64{}, "tee-b")
	if msg := errMessage(t, sA.Method("bytes").Call(ctx)); msg != "network down" {
		t.Errorf("tee half A = %q", msg)
	}
	if msg := errMessage(t, sB.Method("bytes").Call(ctx)); msg != "network down" {
		t.Errorf("tee half B = %q", msg)
	}
}

func TestBodyCancelAndReaderCancel(t *testing.T) {
	ctx := context.Background()

	// Response body cancel without a reader cancels the source with undefined reason.
	body := &sliceBody{chunks: [][]byte{[]byte("a")}}
	surf := BuildSurface(New(200, body), &atomic.Uint64{}, "cancel")
	if res := surf.Body.Cancel.Call(ctx); res.IsErr() {
		t.Fatalf("body.cancel() = %+v", res)
	}
	if !body.cancelled || body.cancelReason.Kind != KindUndefined {
		t.Errorf("source not cancelled with undefined: %+v", body)
	}
	if !surf.BodyUsed().Bool || !surf.Held.Released() {
		t.Errorf("cancel should disturb body and release guard")
	}

	// Cancelling an already-closed stream succeeds.
	if res := surf.Body.Cancel.Call(ctx); res.IsErr() {
		t.Errorf("second cancel = %+v", res)
	}

	// A guard built after the stream ended starts released.
	late2 := BuildSurface(func() *StreamingResponse { r := New(200, body); r.body.s.ended = true; return r }(), nil, "ended")
	if !late2.Held.Released() {
		t.Errorf("guard for ended stream should be released")
	}

	// reader.cancel resolves, closes the stream, and closed resolves.
	body = &sliceBody{chunks: [][]byte{[]byte("a")}}
	surf = BuildSurface(New(200, body), &atomic.Uint64{}, "reader-cancel")
	att, _ := surf.Body.Attach()
	cancelFn, _ := att.Reader.Field("cancel")
	readFn, _ := att.Reader.Field("read")
	releaseFn, _ := att.Reader.Field("releaseLock")
	if res := cancelFn.Func.Call(ctx, StringValue("bye")); res.IsErr() {
		t.Fatalf("reader.cancel = %+v", res)
	}
	if !body.cancelled || body.cancelReason.Str != "bye" {
		t.Errorf("reader.cancel reason = %+v", body.cancelReason)
	}
	if res := readFn.Func.Call(ctx); res.IsErr() {
		t.Errorf("read after cancel = %+v", res)
	} else if d, _ := res.Value.Field("done"); !d.Bool {
		t.Errorf("read after cancel should be done")
	}
	if res := att.Closed.Call(ctx); res.IsErr() {
		t.Errorf("closed after cancel = %+v", res)
	}

	// After releasing a closed stream, read/cancel report detached and closed resolves.
	releaseFn.Func.Call(ctx)
	releaseFn.Func.Call(ctx) // releasing twice is a no-op
	if msg := errMessage(t, readFn.Func.Call(ctx)); msg != "Invalid state: The reader is not attached to a stream" {
		t.Errorf("read after release = %q", msg)
	}
	if msg := errMessage(t, cancelFn.Func.Call(ctx)); msg != "Invalid state: The reader is not attached to a stream" {
		t.Errorf("cancel after release = %q", msg)
	}
	if msg := errMessage(t, att.Closed.Call(ctx)); msg != "Invalid state: Reader released" {
		t.Errorf("closed accessed after release = %q", msg)
	}
}

func TestReleaseWhileClosedPending(t *testing.T) {
	// reader.closed waits while open and rejects once the lock is released.
	ctx := context.Background()
	body := &sliceBody{chunks: [][]byte{[]byte("a")}}
	surf := BuildSurface(New(200, body), &atomic.Uint64{}, "wait")
	att, _ := surf.Body.Attach()
	releaseFn, _ := att.Reader.Field("releaseLock")

	done := make(chan HostResult, 1)
	go func() { done <- att.Closed.Call(ctx) }()
	releaseFn.Func.Call(ctx)
	res := <-done
	if msg := errMessage(t, res); msg != "Invalid state: Reader released" {
		t.Errorf("closed after release-while-open = %q", msg)
	}

	// Deterministically: a waiter that was attached when closed was accessed
	// observes the open release on its next wake-up.
	resp := New(200, &sliceBody{chunks: [][]byte{[]byte("a")}})
	surf = BuildSurface(resp, &atomic.Uint64{}, "wait-direct")
	att, _ = surf.Body.Attach()
	readerID := resp.body.s.reader
	releaseFn, _ = att.Reader.Field("releaseLock")
	releaseFn.Func.Call(ctx)
	if msg := errMessage(t, resp.body.waitClosed(ctx, readerID, true)); msg != "Invalid state: Reader released" {
		t.Errorf("waitClosed after open release = %q", msg)
	}

	// reader.closed honors context cancellation while waiting.
	surf = BuildSurface(New(200, &sliceBody{chunks: [][]byte{[]byte("a")}}), &atomic.Uint64{}, "ctx")
	att, _ = surf.Body.Attach()
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if msg := errMessage(t, att.Closed.Call(cctx)); msg != context.Canceled.Error() {
		t.Errorf("closed with cancelled ctx = %q", msg)
	}
}

func TestReleaseFailsPendingRead(t *testing.T) {
	// A read blocked in NextChunk fails with "Releasing reader" when the lock is released.
	ctx := context.Background()
	body := newBlockingBody([]byte("late"))
	surf := BuildSurface(New(200, body), &atomic.Uint64{}, "pending")
	att, _ := surf.Body.Attach()
	readFn, _ := att.Reader.Field("read")
	releaseFn, _ := att.Reader.Field("releaseLock")

	first := make(chan HostResult, 1)
	go func() { first <- readFn.Func.Call(ctx) }()
	<-body.entered

	// A second read queued behind the pulling one honors ctx cancellation.
	cctx, cancel := context.WithCancel(ctx)
	second := make(chan HostResult, 1)
	go func() { second <- readFn.Func.Call(cctx) }()
	cancel()
	if msg := errMessage(t, <-second); msg != context.Canceled.Error() {
		t.Errorf("queued read with cancelled ctx = %q", msg)
	}

	releaseFn.Func.Call(ctx)
	close(body.release)
	if msg := errMessage(t, <-first); msg != "Invalid state: Releasing reader" {
		t.Errorf("pending read after release = %q", msg)
	}
}

func TestAsyncIteratorDrainAndFinished(t *testing.T) {
	ctx := context.Background()
	body := &sliceBody{chunks: [][]byte{[]byte("one")}}
	surf := BuildSurface(New(200, body), &atomic.Uint64{}, "drain")
	it := surf.Body.Iterate.Call(ctx)
	nextFn, _ := it.Value.Field("next")
	retFn, _ := it.Value.Field("return")

	if s := nextFn.Func.Call(ctx); s.IsErr() {
		t.Fatalf("next 1 = %+v", s)
	}
	s := nextFn.Func.Call(ctx)
	if d, _ := s.Value.Field("done"); s.IsErr() || !d.Bool {
		t.Fatalf("next at EOF = %+v", s)
	}
	if surf.Body.Locked().Bool {
		t.Errorf("iterator should release lock at EOF")
	}
	// next/return after finishing report done without error.
	for _, fn := range []*HostFunction{nextFn.Func, retFn.Func} {
		r := fn.Call(ctx)
		if d, _ := r.Value.Field("done"); r.IsErr() || !d.Bool {
			t.Errorf("after finish = %+v", r)
		}
	}

	// return() on an errored stream reports the stream error.
	boom := ErrorValue(NamedError("TypeError", "kaput"))
	surf = BuildSurface(New(200, &sliceBody{errReason: &boom}), &atomic.Uint64{}, "iter-err")
	it = surf.Body.Iterate.Call(ctx)
	nextFn, _ = it.Value.Field("next")
	retFn, _ = it.Value.Field("return")
	if msg := errMessage(t, nextFn.Func.Call(ctx)); msg != "kaput" {
		t.Errorf("next on errored = %q", msg)
	}
	// The errored next() finishes the iterator, so return() reports done.
	if r := retFn.Func.Call(ctx); r.IsErr() {
		t.Errorf("return after errored next = %+v", r)
	}

	// return() on a live iterator whose stream errored reports the stream error.
	resp := New(200, &sliceBody{chunks: [][]byte{[]byte("a")}})
	surf = BuildSurface(resp, &atomic.Uint64{}, "iter-err-return")
	it = surf.Body.Iterate.Call(ctx)
	retFn, _ = it.Value.Field("return")
	resp.body.mu.Lock()
	resp.body.s.flow = flowErrored
	resp.body.s.flowErr = boom
	resp.body.mu.Unlock()
	if msg := errMessage(t, retFn.Func.Call(ctx)); msg != "kaput" {
		t.Errorf("return on errored = %q", msg)
	}
}

func TestEpochObserveQueuedOps(t *testing.T) {
	// Operations queued in an earlier epoch start when the epoch advances.
	s := newStream(&sliceBody{})
	s.enqueue(1, streamOp{kind: opCancelStream})
	s.enqueue(1, streamOp{kind: opRead, id: 42})
	if len(s.queued) != 2 {
		t.Fatalf("queued = %d, want 2", len(s.queued))
	}
	s.observe(1)
	if len(s.queued) != 2 {
		t.Fatalf("same-epoch observe should not start ops")
	}
	s.observe(2)
	if len(s.queued) != 0 || len(s.started) != 2 {
		t.Fatalf("observe(2) queued=%d started=%d", len(s.queued), len(s.started))
	}
}

func TestParseJSONEscapesAndValues(t *testing.T) {
	ok := []struct {
		in   string
		want HostValue
	}{
		{"\"a\\nb\"", StringValue("a\nb")},
		{"\"\\r\\t\\b\\f\"", StringValue("\r\t\b\f")},
		{"\"\\\\\\\"\\/\"", StringValue("\\\"/")},
		{"\"\\u0041\\u00e9\"", StringValue("Aé")},
		{"\"\\uD834\\uDD1E\"", StringValue("\U0001D11E")},
		{"\"héllo\"", StringValue("héllo")},
		{"-0", NumberValue(0)},
		{"-12", NumberValue(-12)},
		{"1.5e3", NumberValue(1500)},
		{"2E-2", NumberValue(0.02)},
		{"7e+1", NumberValue(70)},
		{" \t\r\n42 ", NumberValue(42)},
		{"true", BoolValue(true)},
		{"false", BoolValue(false)},
		{"null", NullValue()},
	}
	for _, tc := range ok {
		res := ParseJSON(tc.in)
		if res.IsErr() {
			t.Errorf("ParseJSON(%q) failed: %+v", tc.in, res.Err)
			continue
		}
		if res.Value.Kind != tc.want.Kind || res.Value.Str != tc.want.Str || res.Value.Number != tc.want.Number || res.Value.Bool != tc.want.Bool {
			t.Errorf("ParseJSON(%q) = %+v, want %+v", tc.in, res.Value, tc.want)
		}
	}

	// Overflowing numbers become ±Inf.
	if r := ParseJSON("1e400"); r.IsErr() || !math.IsInf(r.Value.Number, 1) {
		t.Errorf("1e400 = %+v, want +Inf", r)
	}
	if r := ParseJSON("-1e400"); r.IsErr() || !math.IsInf(r.Value.Number, -1) {
		t.Errorf("-1e400 = %+v, want -Inf", r)
	}
	// Exponent marker without digits is left for the trailing-token check.
	if r := ParseJSON("1e"); !r.IsErr() {
		t.Errorf("1e should fail")
	}

	// Nested arrays and objects.
	r := ParseJSON("{\"a\":[[],{},[1,{\"b\":null}]],\"c\":{}}")
	if r.IsErr() {
		t.Fatalf("nested parse failed: %+v", r.Err)
	}
	a, _ := r.Value.Field("a")
	if len(a.Array) != 3 || a.Array[0].Kind != KindArray || a.Array[1].Kind != KindObject || len(a.Array[2].Array) != 2 {
		t.Errorf("nested a = %+v", a)
	}
	if b, ok := a.Array[2].Array[1].Field("b"); !ok || b.Kind != KindNull {
		t.Errorf("nested b = %+v", b)
	}
}

func TestParseJSONErrors(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{"\"\\x\"", "Invalid escape character x"},
		{"\"\\", "Unterminated string"},
		{"\"\\uZZZZ\"", "\\u must be followed by 4 hex digits"},
		{"\"\\u12", "\\u must be followed by 4 hex digits"},
		{"\"a\nb\"", "Unterminated string"},
		{"\"\\q", "Invalid escape character q"},
		{"-", "Invalid number"},
		{"-a", "Invalid number"},
		{"1.e5", "Invalid digits after decimal point"},
		{"undefined", "Unexpected identifier \"undefined\""},
		{"nul", "Unexpected identifier \"nul\""},
		{"abc_1$", "Unexpected identifier \"abc_1$\""},
		{"]", "Unexpected token ']'"},
		{"@", "Unrecognized token '@'"},
		{"é", "Unrecognized token 'é'"},
		{"[", "Unexpected EOF"},
		{"[1", "Expected ']'"},
		{"[1 2]", "Expected ']'"},
		{"[1,", "Unexpected EOF"},
		{"[@]", "Unrecognized token '@'"},
		{"[1@", "Unrecognized token '@'"},
		{"[1,@", "Unrecognized token '@'"},
		{"[1,x]", "Unexpected identifier \"x\""},
		{"{", "Expected '}'"},
		{"{@", "Unrecognized token '@'"},
		{"{1:2}", "Expected '}'"},
		{"{\"a\"", "Expected ':' before value in object property definition"},
		{"{\"a\"@", "Unrecognized token '@'"},
		{"{\"a\":@", "Unrecognized token '@'"},
		{"{\"a\":}", "Unexpected token '}'"},
		{"{\"a\":1@", "Unrecognized token '@'"},
		{"{\"a\":1 \"b\"", "Expected '}'"},
		{"{\"a\":1,", "Property name must be a string literal"},
		{"{\"a\":1,@", "Unrecognized token '@'"},
		{"{} []", "Unable to parse JSON string"},
		{"1 @", "Unable to parse JSON string"},
	}
	for _, tc := range cases {
		want := "JSON Parse error: " + tc.want
		if got := JSONParseError(tc.input); got != want {
			t.Errorf("JSONParseError(%q) = %q, want %q", tc.input, got, want)
		}
		if res := ParseJSON(tc.input); !res.IsErr() || res.Err.Err.Name != "SyntaxError" {
			t.Errorf("ParseJSON(%q) should be SyntaxError, got %+v", tc.input, res)
		}
	}

	// JSONParseError on valid input returns the generic message.
	if got := JSONParseError("[1]"); got != "JSON Parse error: Unable to parse JSON string" {
		t.Errorf("JSONParseError(valid) = %q", got)
	}
}

// stepBody hands out one chunk per send on step; each call signals entered first.
type stepBody struct {
	entered chan struct{}
	step    chan []byte
}

func newStepBody() *stepBody {
	return &stepBody{entered: make(chan struct{}, 8), step: make(chan []byte)}
}

func (b *stepBody) NextChunk(ctx context.Context) ([]byte, bool, *HostValue) {
	b.entered <- struct{}{}
	select {
	case c, ok := <-b.step:
		return c, ok, nil
	case <-ctx.Done():
		e := typeError(ctx.Err().Error())
		return nil, false, &e
	}
}

func (b *stepBody) Cancel(HostValue) {}

// settleWindow gives a goroutine time to park on a notify channel so the
// wakeup path (rather than the fast path) is exercised. Correctness does not
// depend on it.
const settleWindow = 20 * time.Millisecond

func readStep(t *testing.T, res HostResult) (string, bool) {
	t.Helper()
	if res.IsErr() {
		t.Fatalf("read failed: %+v", res)
	}
	v, _ := res.Value.Field("value")
	d, _ := res.Value.Field("done")
	return string(v.Bytes), d.Bool
}

func TestUnsupportedStreamMethods(t *testing.T) {
	ctx := context.Background()
	surf := BuildSurface(New(200, &sliceBody{}), &atomic.Uint64{}, "unsupported")
	want := map[string]string{
		"tee":         "ReadableStream.tee()",
		"pipeThrough": "ReadableStream.pipeThrough()",
		"pipeTo":      "ReadableStream.pipeTo()",
	}
	for _, m := range surf.Body.Unsupported {
		name, ok := want[m.Name]
		if !ok {
			t.Fatalf("unexpected unsupported method %q", m.Name)
		}
		delete(want, m.Name)
		res := m.Func.Call(ctx, StringValue("arg"))
		msg := errMessage(t, res)
		exp := name + " is not supported in this runtime; read the body with bytes(), text() or arrayBuffer()."
		if msg != exp || res.Err.Err.Name != "TypeError" {
			t.Errorf("%s() = %s: %q, want TypeError: %q", m.Name, res.Err.Err.Name, msg, exp)
		}
	}
	if len(want) != 0 {
		t.Errorf("missing unsupported methods: %v", want)
	}
}

func TestHalfBodyWaitsForSiblingPull(t *testing.T) {
	ctx := context.Background()
	src := newBlockingBody([]byte("shared"))
	tee := newTeeState(src)
	h0, h1 := &halfBody{tee: tee, side: 0}, &halfBody{tee: tee, side: 1}

	type out struct {
		chunk []byte
		ok    bool
		err   *HostValue
	}
	first := make(chan out, 1)
	go func() {
		c, ok, e := h0.NextChunk(ctx)
		first <- out{c, ok, e}
	}()
	<-src.entered

	// While side 0 is pulling, side 1 waits; a cancelled ctx ends the wait.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, ok, e := h1.NextChunk(cctx); ok || e == nil || e.Err.Message != context.Canceled.Error() {
		t.Fatalf("waiting half with cancelled ctx = ok=%v err=%+v", ok, e)
	}

	// A waiting half is woken when the sibling's pull lands and gets its copy.
	second := make(chan out, 1)
	go func() {
		c, ok, e := h1.NextChunk(ctx)
		second <- out{c, ok, e}
	}()
	time.Sleep(settleWindow)
	close(src.release)
	for i, ch := range []chan out{first, second} {
		o := <-ch
		if !o.ok || o.err != nil || string(o.chunk) != "shared" {
			t.Fatalf("half %d = %+v, want shared", i, o)
		}
	}

	// Both halves then observe the end of the source.
	for i, h := range []*halfBody{h0, h1} {
		if _, ok, e := h.NextChunk(ctx); ok || e != nil {
			t.Fatalf("half %d after EOF = ok=%v err=%+v", i, ok, e)
		}
	}
}

func TestHalfBodyCancelAndEndedBody(t *testing.T) {
	ctx := context.Background()
	src := &sliceBody{chunks: [][]byte{[]byte("a")}}
	tee := newTeeState(src)
	h0, h1 := &halfBody{tee: tee, side: 0}, &halfBody{tee: tee, side: 1}

	// A cancelled half drops its queue and stops receiving copies.
	h1.Cancel(StringValue("one"))
	if c, ok, _ := h0.NextChunk(ctx); !ok || string(c) != "a" {
		t.Fatalf("h0 = %q %v", c, ok)
	}
	if len(tee.queued[1]) != 0 || src.cancelled {
		t.Fatalf("cancelled half queued=%d source cancelled=%v", len(tee.queued[1]), src.cancelled)
	}
	h0.Cancel(StringValue("two"))
	if !src.cancelled || src.cancelReason.Str != "two" {
		t.Fatalf("source cancel = %v %+v", src.cancelled, src.cancelReason)
	}
	if _, ok, e := h0.NextChunk(ctx); ok || e != nil {
		t.Fatalf("after both cancel = %v %+v", ok, e)
	}

	// endedBody is always at EOF and ignores cancel.
	var eb endedBody
	eb.Cancel(StringValue("x"))
	if c, ok, e := eb.NextChunk(ctx); c != nil || ok || e != nil {
		t.Fatalf("endedBody = %v %v %+v", c, ok, e)
	}
}

func TestConcurrentReadsWakeInOrder(t *testing.T) {
	ctx := context.Background()
	body := newStepBody()
	surf := BuildSurface(New(200, body), &atomic.Uint64{}, "order")
	att, _ := surf.Body.Attach()
	readFn, _ := att.Reader.Field("read")

	first := make(chan HostResult, 1)
	go func() { first <- readFn.Func.Call(ctx) }()
	<-body.entered

	// The second read parks on notify until the first settles, then pulls.
	second := make(chan HostResult, 1)
	go func() { second <- readFn.Func.Call(ctx) }()
	time.Sleep(settleWindow)
	body.step <- []byte("one")
	if v, done := readStep(t, <-first); v != "one" || done {
		t.Fatalf("first read = %q done=%v", v, done)
	}
	<-body.entered
	body.step <- []byte("two")
	if v, done := readStep(t, <-second); v != "two" || done {
		t.Fatalf("second read = %q done=%v", v, done)
	}
}

func TestAbandonedReadDoesNotBlockQueue(t *testing.T) {
	ctx := context.Background()
	body := newBlockingBody([]byte("late"))
	surf := BuildSurface(New(200, body), &atomic.Uint64{}, "abandon")
	att, _ := surf.Body.Attach()
	readFn, _ := att.Reader.Field("read")

	first := make(chan HostResult, 1)
	go func() { first <- readFn.Func.Call(ctx) }()
	<-body.entered

	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if msg := errMessage(t, readFn.Func.Call(cctx)); msg != context.Canceled.Error() {
		t.Fatalf("abandoned read = %q", msg)
	}
	close(body.release)
	if v, done := readStep(t, <-first); v != "late" || done {
		t.Fatalf("first read = %q done=%v", v, done)
	}

	// The abandoned ticket no longer holds the front of the queue.
	res := make(chan HostResult, 1)
	go func() { res <- readFn.Func.Call(ctx) }()
	select {
	case r := <-res:
		if _, done := readStep(t, r); !done {
			t.Fatalf("read after abandon not done: %+v", r)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("read after abandoned ticket blocked")
	}
}

func TestReleaseDuringPullStashesChunk(t *testing.T) {
	ctx := context.Background()
	body := newBlockingBody([]byte("kept"))
	surf := BuildSurface(New(200, body), &atomic.Uint64{}, "stash")
	att, _ := surf.Body.Attach()
	readFn, _ := att.Reader.Field("read")
	releaseFn, _ := att.Reader.Field("releaseLock")

	first := make(chan HostResult, 1)
	go func() { first <- readFn.Func.Call(ctx) }()
	<-body.entered
	releaseFn.Func.Call(ctx)
	close(body.release)
	if msg := errMessage(t, <-first); msg != "Invalid state: Releasing reader" {
		t.Fatalf("released read = %q", msg)
	}

	// The chunk that landed after release is served to the next reader.
	att2, ok := surf.Body.Attach()
	if !ok {
		t.Fatal("re-attach failed")
	}
	read2, _ := att2.Reader.Field("read")
	if v, done := readStep(t, read2.Func.Call(ctx)); v != "kept" || done {
		t.Fatalf("stashed read = %q done=%v", v, done)
	}
	if _, done := readStep(t, read2.Func.Call(ctx)); !done {
		t.Fatal("expected EOF after stashed chunk")
	}
}

func TestCancelDuringPullSettlesDone(t *testing.T) {
	ctx := context.Background()
	body := newBlockingBody([]byte("dropped"))
	surf := BuildSurface(New(200, body), &atomic.Uint64{}, "cancel-pull")
	att, _ := surf.Body.Attach()
	readFn, _ := att.Reader.Field("read")
	cancelFn, _ := att.Reader.Field("cancel")

	first := make(chan HostResult, 1)
	go func() { first <- readFn.Func.Call(ctx) }()
	<-body.entered
	if r := cancelFn.Func.Call(ctx, StringValue("stop")); r.IsErr() {
		t.Fatalf("cancel = %+v", r)
	}
	close(body.release)
	if v, done := readStep(t, <-first); !done || v != "" {
		t.Fatalf("read across cancel = %q done=%v, want done", v, done)
	}
	if s := surf.Body; s == nil {
		t.Fatal("missing body")
	}
}

func TestConsumeAfterReadWhileLocked(t *testing.T) {
	ctx := context.Background()
	body := &sliceBody{chunks: [][]byte{[]byte("a"), []byte("b")}}
	surf := BuildSurface(New(200, body), &atomic.Uint64{}, "used")
	att, _ := surf.Body.Attach()
	readFn, _ := att.Reader.Field("read")
	readStep(t, readFn.Func.Call(ctx))
	if msg := errMessage(t, surf.Method("text").Call(ctx)); msg != "Body already used" {
		t.Fatalf("text() after read = %q", msg)
	}
	// Consuming an unlocked body that was cancelled also fails the same way.
	other := BuildSurface(New(200, &sliceBody{chunks: [][]byte{[]byte("x")}}), &atomic.Uint64{}, "cancelled")
	other.Body.Cancel.Call(ctx, StringValue("gone"))
	if msg := errMessage(t, other.Method("text").Call(ctx)); msg != "Body already used" {
		t.Fatalf("text() after cancel = %q", msg)
	}

	// The reader still owns the stream and keeps reading.
	if v, _ := readStep(t, readFn.Func.Call(ctx)); v != "b" {
		t.Fatalf("read after failed consume = %q", v)
	}
}

func TestReleaseKeepsOtherTickets(t *testing.T) {
	s := newStream(&sliceBody{})
	s.hasReader, s.reader = true, 1
	s.started[10] = &progress{kind: progressRead, reader: 1}
	s.started[11] = &progress{kind: progressRead, reader: 2}
	s.reading = []uint64{10, 11}
	s.release(1)
	if len(s.reading) != 1 || s.reading[0] != 11 {
		t.Fatalf("reading after release = %v", s.reading)
	}
	if p := s.started[10]; p.kind != progressDone || !p.done.IsErr() {
		t.Fatalf("released ticket = %+v", p)
	}
	if p := s.started[11]; p.kind != progressRead {
		t.Fatalf("other ticket = %+v", p)
	}
}

func TestDecodeUTF8MaximalSubparts(t *testing.T) {
	const r = "\uFFFD"
	cases := []struct {
		in   string
		want string
	}{
		{"ok", "ok"},
		{"\xEF\xBB\xBFbom", "bom"},
		{"\xEF\xBF\xBD", r},
		{"\xFF\xFF", r + r},
		{"a\xC2", "a" + r},
		{"\xC2A", r + "A"},
		{"\xC0\xAF", r + r},
		{"\xE2\x82", r},
		{"\xE2\x82A", r + "A"},
		{"\xE0\x80", r + r},
		{"\xE0\xA0", r},
		{"\xED\xA0\x80", r + r + r},
		{"\xED\x9F", r},
		{"\xEE\x80", r},
		{"\xF0\x90\x80", r},
		{"\xF0\x80", r + r},
		{"\xF1\x80\x80A", r + "A"},
		{"\xF4\x8F\xBF", r},
		{"\xF4\x90", r + r},
		{"\xF5\x80", r + r},
		{"\x80", r},
	}
	for _, tc := range cases {
		if got := DecodeUTF8([]byte(tc.in)); got != tc.want {
			t.Errorf("DecodeUTF8(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestParseJSONUnicodeEscapesAndUnderflow(t *testing.T) {
	for in, want := range map[string]string{
		"\"\\u00e9\"":        "é",
		"\"\\u00E9\"":        "é",
		"\"\\uD83D\\uDE00\"": "😀",
	} {
		if r := ParseJSON(in); r.IsErr() || r.Value.Str != want {
			t.Errorf("ParseJSON(%q) = %+v, want %q", in, r, want)
		}
	}
	for _, in := range []string{"\"\\u12G4\"", "\"\\u12\"", "\"\\u-123\""} {
		if got := JSONParseError(in); got != "JSON Parse error: \\u must be followed by 4 hex digits" {
			t.Errorf("JSONParseError(%q) = %q", in, got)
		}
	}
	if r := ParseJSON("1e-400"); r.IsErr() || r.Value.Number != 0 {
		t.Errorf("1e-400 = %+v, want 0", r)
	}
}
