package hostfunc

import (
	"context"
	"testing"
	"time"
)

// blockingBody is an HttpBody that only blocks: each chunk arrives on a
// channel, as from a network read.
type blockingBody struct {
	chunks    chan []byte
	cancelled chan HostValue
}

func (b *blockingBody) NextChunk(ctx context.Context) ([]byte, bool, *HostValue) {
	select {
	case c, ok := <-b.chunks:
		return c, ok, nil
	case <-ctx.Done():
		return nil, false, nil
	}
}

func (b *blockingBody) Cancel(reason HostValue) { b.cancelled <- reason }

// method returns the task function key of a response surface.
func surfaceMethod(t *testing.T, s ResponseSurface, key string) *HostFunction {
	for _, m := range s.Methods {
		if m.Key.ToStringLossy() == key {
			return m.Value.FuncVal
		}
	}
	t.Fatalf("no method %q", key)
	return nil
}

func TestBlockingBodyTee(t *testing.T) {
	// A blocking body is read from a goroutine; a clone gets every chunk too.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	body := &blockingBody{chunks: make(chan []byte), cancelled: make(chan HostValue, 1)}
	r := NewStreamingResponse(200, body)
	s := r.Surface("r")
	cl := surfaceMethod(t, s, "clone").CallSync(nil, nil)
	if cl.Now.IsErr() || cl.Now.Value.Kind != HostResponse {
		t.Fatalf("clone() = %+v", cl.Now)
	}
	text, _ := surfaceMethod(t, s, "text").StartTask(nil)
	copyText, _ := surfaceMethod(t, cl.Now.Value.ResponseVal.Surface("c"), "text").StartTask(nil)
	go func() {
		body.chunks <- []byte("hel")
		body.chunks <- []byte("lo")
		close(body.chunks)
	}()
	for _, task := range []Task{text, copyText} {
		got := awaitTask(ctx, task)
		if s, _ := got.Value.AsStr(); got.IsErr() || s != "hello" {
			t.Errorf("text() = %+v, want hello", got)
		}
	}
}

func TestBlockingBodyCancel(t *testing.T) {
	// Cancelling stops the pull in flight and tells the body why.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	body := &blockingBody{chunks: make(chan []byte), cancelled: make(chan HostValue, 1)}
	s := NewStreamingResponse(200, body).Surface("r")
	reader, _, ok := s.Body.Attach()
	if !ok {
		t.Fatal("Attach() refused an unlocked body")
	}
	read, _ := reader.ObjectVal[0].Value.FuncVal.StartTask(nil)
	if _, done := read.Poll(func() {}); done {
		t.Fatal("read() finished before a chunk arrived")
	}
	stop, _ := reader.ObjectVal[1].Value.FuncVal.StartTask([]HostValue{StringValue("why")})
	if got := awaitTask(ctx, stop); got.IsErr() {
		t.Fatalf("cancel() = %+v", got)
	}
	if why, _ := (<-body.cancelled).AsStr(); why != "why" {
		t.Errorf("Cancel reason = %q, want why", why)
	}
	got := awaitTask(ctx, read)
	if done, _ := got.Value.Get("done"); got.IsErr() || !done.BoolVal {
		t.Errorf("read() after cancel = %+v, want done", got)
	}
}
