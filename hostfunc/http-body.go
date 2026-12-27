package hostfunc

import (
	"context"
	"sync"
)

// HttpBody supplies chunks of a streaming HTTP response body to the program.
type HttpBody interface {
	// NextChunk returns the next chunk of bytes, blocking until one arrives.
	// Returning (nil, false, nil) signals clean end-of-stream; returning a
	// non-nil errReason signals a stream error exposed to the program.
	NextChunk(ctx context.Context) (chunk []byte, ok bool, errReason *HostValue)

	// Cancel notifies the body that the program cancelled it with reason.
	// No further chunks will be read after Cancel.
	Cancel(reason HostValue)
}

// ChunkPoller is an HttpBody that can answer without blocking. A body that
// implements it is polled on the run's thread instead of read from a
// goroutine, so when its chunks arrive is up to the host.
type ChunkPoller interface {
	// PollChunk returns the next chunk as NextChunk does, with ready true.
	// When no chunk is available yet it returns ready false and arranges for
	// wake to be called, from any goroutine, once polling again can make
	// progress.
	PollChunk(wake func()) (chunk []byte, ok bool, errReason *HostValue, ready bool)
}

// chunk is one answer of a body: data, the end of the body, or its failure.
type chunk struct {
	data []byte
	end  bool
	err  *HostValue
}

// chunkSource is a body as the stream reads it: polled on the run's thread.
type chunkSource interface {
	// poll returns the next chunk and true, or false after arranging for wake
	// to be called once polling again can make progress.
	poll(wake func()) (chunk, bool)
	// cancel ends the body with reason; no chunk is read after it.
	cancel(reason HostValue)
}

// sourceOf is the chunk source reading body: polled when it can be, read
// from a goroutine otherwise.
func sourceOf(body HttpBody) chunkSource {
	if p, ok := body.(ChunkPoller); ok {
		return polledBody{body: body, poller: p}
	}
	ctx, stop := context.WithCancel(context.Background())
	return &pulledBody{body: body, ctx: ctx, stop: stop}
}

// isData reports whether c is a chunk of data rather than how the body ended.
func (c chunk) isData() bool { return !c.end && c.err == nil }

func toChunk(data []byte, ok bool, errReason *HostValue) chunk {
	if errReason != nil {
		return chunk{err: errReason}
	}
	if !ok {
		return chunk{end: true}
	}
	return chunk{data: data}
}

// polledBody reads a ChunkPoller directly.
type polledBody struct {
	body   HttpBody
	poller ChunkPoller
}

func (b polledBody) poll(wake func()) (chunk, bool) {
	data, ok, errReason, ready := b.poller.PollChunk(wake)
	if !ready {
		return chunk{}, false
	}
	return toChunk(data, ok, errReason), true
}

func (b polledBody) cancel(reason HostValue) { b.body.Cancel(reason) }

// pulledBody reads a blocking HttpBody one chunk at a time on a goroutine:
// a poll with no chunk waiting starts the pull and pends until it finishes.
type pulledBody struct {
	body HttpBody
	// ctx ends when the body is cancelled, stopping a pull in flight.
	ctx  context.Context
	stop context.CancelFunc

	mu sync.Mutex
	// pulling is set while a goroutine waits on NextChunk.
	pulling bool
	// hasGot records whether got holds a pulled chunk waiting for poll.
	hasGot bool
	// got is the chunk the last pull returned, until a poll takes it.
	got  chunk
	wake func()
}

func (b *pulledBody) poll(wake func()) (chunk, bool) {
	// Take a pulled chunk, or start a pull that wakes the poller when done.
	b.mu.Lock()
	if b.hasGot {
		c := b.got
		b.got = chunk{}
		b.hasGot = false
		b.mu.Unlock()
		return c, true
	}
	b.wake = wake
	if !b.pulling {
		b.pulling = true
		go b.pull()
	}
	b.mu.Unlock()
	return chunk{}, false
}

// pull runs one NextChunk and hands its answer to the next poll.
func (b *pulledBody) pull() {
	// Read the chunk, then store it and take the waiting wake.
	c := toChunk(b.body.NextChunk(b.ctx))
	b.mu.Lock()
	b.pulling = false
	b.got = c
	b.hasGot = true
	wake := b.wake
	b.wake = nil
	b.mu.Unlock()
	if wake != nil {
		wake()
	}
}

func (b *pulledBody) cancel(reason HostValue) {
	b.stop()
	b.body.Cancel(reason)
}

// endedBody is a body with no chunks, left in place of one being split.
type endedBody struct{}

func (endedBody) poll(func()) (chunk, bool) { return chunk{end: true}, true }

func (endedBody) cancel(HostValue) {}

// tee is a body split in two for Response.clone: a chunk one half reads
// first waits in the other's queue. The source is cancelled once both
// halves are.
type tee struct {
	mu        sync.Mutex
	source    chunkSource
	queued    [2][][]byte
	head      [2]int
	cancelled [2]bool
	// hasEnd records whether end holds the terminal chunk of the source.
	hasEnd bool
	// end is how the source ended, once it has: its end or its failure.
	end   chunk
	wakes [2]func()
}

// half is one side of a tee.
type half struct {
	t    *tee
	side int
}

func (h half) poll(wake func()) (chunk, bool) {
	// Serve this side's queue, then the end, then pull from the source.
	t := h.t
	t.mu.Lock()
	defer t.mu.Unlock()
	side, other := h.side, 1-h.side

	// This side's queued chunk, else how the source ended.
	if q, idx := t.queued[side], t.head[side]; idx < len(q) {
		data := q[idx]
		q[idx] = nil
		idx++
		if idx == len(q) {
			t.queued[side] = q[:0]
			t.head[side] = 0
		} else if idx >= len(q)-idx {
			// Reuse the consumed prefix once we can move each remaining chunk
			// at most once per chunk read. Clear duplicate references for GC.
			n := copy(q, q[idx:])
			clear(q[n:])
			t.queued[side] = q[:n]
			t.head[side] = 0
		} else {
			t.head[side] = idx
		}
		return chunk{data: data}, true
	}
	if t.hasEnd {
		return t.end, true
	}

	// Pull from the source, waking this side when it has more.
	c, ok := t.source.poll(wake)
	if !ok {
		t.wakes[side] = wake
		return chunk{}, false
	}
	if c.isData() {
		// A chunk: the other side gets it too, unless it was cancelled.
		if !t.cancelled[other] {
			t.queued[other] = append(t.queued[other], c.data)
		}
		t.wakeSide(other)
		return c, true
	}
	t.end = c
	t.hasEnd = true
	t.wakeSide(other)
	return c, true
}

// wakeSide wakes the poller waiting on side, if any.
func (t *tee) wakeSide(side int) {
	if w := t.wakes[side]; w != nil {
		t.wakes[side] = nil
		w()
	}
}

func (h half) cancel(reason HostValue) {
	// Drop this side's queue; cancel the source once both sides let go.
	t := h.t
	t.mu.Lock()
	defer t.mu.Unlock()
	t.cancelled[h.side] = true
	t.queued[h.side] = nil
	t.head[h.side] = 0
	if t.cancelled[0] && t.cancelled[1] && !t.hasEnd {
		t.end = chunk{end: true}
		t.hasEnd = true
		t.source.cancel(reason)
	}
}
