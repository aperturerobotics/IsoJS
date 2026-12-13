package streaming

import (
	"context"
	"fmt"
	"math"
	"sync"
)

// consumerReaderID is the sentinel reader ID reserved for whole-body consumption
// methods (text, json, bytes, arrayBuffer).
const consumerReaderID uint64 = math.MaxUint64

type flowState uint8

const (
	flowReadable flowState = iota
	flowClosed
	flowErrored
)

type consumeKind uint8

const (
	consumeText consumeKind = iota
	consumeJSON
	consumeBytes
	consumeArrayBuffer
)

type opKind uint8

const (
	opConsume opKind = iota
	opRead
	opCancelReader
	opCancelStream
	opNext
	opReturn
)

type streamOp struct {
	kind    opKind
	consume consumeKind
	id      uint64
	reason  HostValue
}

type queuedOp struct {
	ticket uint64
	epoch  uint64
	op     streamOp
}

type progressKind uint8

const (
	progressDone progressKind = iota
	progressRead
	progressConsume
)

type progress struct {
	kind    progressKind
	done    HostResult
	reader  uint64
	hasIter bool
	iter    uint64
	consume consumeKind
	buf     []byte
}

type iterState struct {
	reader   uint64
	finished bool
}

type stream struct {
	body         HttpBody
	flow         flowState
	flowErr      HostValue
	disturbed    bool
	hasReader    bool
	reader       uint64
	nextID       uint64
	queued       []queuedOp
	started      map[uint64]*progress
	reading      []uint64
	pulling      bool
	iters        map[uint64]*iterState
	releasedOpen map[uint64]struct{}
	notify       chan struct{}
	// stash holds chunks pulled from the body for a read that settled
	// (released or cancelled) while the pull was in flight, so the next read
	// sees them instead of losing them.
	stash  [][]byte
	ended  bool
	guards []*SuspendGuard
}

func typeError(msg string) HostValue {
	return ErrorValue(NamedError("TypeError", msg))
}

func lockedError() HostValue {
	return typeError("Invalid state: ReadableStream is locked")
}

func releasedError() HostValue {
	return typeError("Invalid state: Reader released")
}

func detachedError() HostValue {
	return typeError("Invalid state: The reader is not attached to a stream")
}

func unsupportedError(name string) HostValue {
	return typeError(fmt.Sprintf("%s is not supported in this runtime; read the body with bytes(), text() or arrayBuffer().", name))
}

func stepObject(value HostValue, done bool) HostValue {
	return ObjectValue(
		ObjectField{Key: "value", Value: value},
		ObjectField{Key: "done", Value: BoolValue(done)},
	)
}

func newStream(body HttpBody) *stream {
	return &stream{
		body:         body,
		flow:         flowReadable,
		started:      make(map[uint64]*progress),
		iters:        make(map[uint64]*iterState),
		releasedOpen: make(map[uint64]struct{}),
		notify:       make(chan struct{}),
	}
}

func (s *stream) allocID() uint64 {
	s.nextID++
	return s.nextID
}

func (s *stream) wake() {
	close(s.notify)
	s.notify = make(chan struct{})
}

func (s *stream) markEnded() {
	// Release all suspend guards once the program observes that no more data can arrive.
	s.ended = true
	for _, g := range s.guards {
		g.Release()
	}
	s.guards = nil
}

func (s *stream) tee() (*stream, *HostValue) {
	// Only an undisturbed, unlocked body can be split for Response.clone().
	if s.disturbed || s.hasReader {
		errVal := typeError("Body is disturbed or locked")
		return nil, &errVal
	}
	source := s.body
	s.body = endedBody{}

	// Share the source between two halves and give one to this stream and one to
	// the copy.
	shared := newTeeState(source)
	s.body = &halfBody{tee: shared, side: 0}
	return newStream(&halfBody{tee: shared, side: 1}), nil
}

// dropFront discards the first n elements of a FIFO slice, zeroing popped slots
// and releasing the backing array once the queue drains.
func dropFront[T any](s []T, n int) []T {
	clear(s[:n])
	if n >= len(s) {
		return nil
	}
	return s[n:]
}

func (s *stream) observe(now uint64) {
	// Start every queued operation created in an earlier epoch.
	i := 0
	for i < len(s.queued) && s.queued[i].epoch < now {
		q := s.queued[i]
		i++
		s.start(q.ticket, q.op)
	}
	if i > 0 {
		s.queued = dropFront(s.queued, i)
	}
}

func (s *stream) startThrough(ticket uint64) {
	// Start queued operations in FIFO order up to and including ticket.
	i := 0
	for i < len(s.queued) {
		q := s.queued[i]
		i++
		s.start(q.ticket, q.op)
		if q.ticket == ticket {
			break
		}
	}
	if i > 0 {
		s.queued = dropFront(s.queued, i)
	}
}

func (s *stream) enqueue(now uint64, op streamOp) uint64 {
	// Flush earlier epochs before assigning a new ticket.
	s.observe(now)
	ticket := s.allocID()
	s.queued = append(s.queued, queuedOp{ticket: ticket, epoch: now, op: op})
	return ticket
}

func (s *stream) start(ticket uint64, op streamOp) {
	// Transition an operation from queued to started and notify waiters.
	var p *progress
	switch op.kind {
	case opConsume:
		p = s.startConsume(ticket, op.consume)
	case opRead:
		p = s.startRead(ticket, op.id)
	case opCancelReader:
		if !s.hasReader || s.reader != op.id {
			p = &progress{kind: progressDone, done: ErrResult(detachedError())}
		} else {
			p = &progress{kind: progressDone, done: s.cancel(op.reason)}
		}
	case opCancelStream:
		if s.hasReader {
			p = &progress{kind: progressDone, done: ErrResult(lockedError())}
		} else {
			p = &progress{kind: progressDone, done: s.cancel(op.reason)}
		}
	case opNext:
		p = s.startNext(ticket, op.id)
	case opReturn:
		p = s.startReturn(op.id)
	}
	s.started[ticket] = p
	s.wake()
}

func (s *stream) startConsume(ticket uint64, kind consumeKind) *progress {
	// Reject already-used or locked bodies, otherwise claim the stream for consumption.
	if s.disturbed {
		if !s.hasReader {
			s.markEnded()
		}
		return &progress{kind: progressDone, done: ErrResult(typeError("Body already used"))}
	}
	if s.hasReader {
		return &progress{kind: progressDone, done: ErrResult(lockedError())}
	}
	s.hasReader = true
	s.reader = consumerReaderID
	s.disturbed = true
	s.reading = append(s.reading, ticket)
	return &progress{kind: progressConsume, consume: kind}
}

func (s *stream) startRead(ticket, reader uint64) *progress {
	// Ensure the caller still holds the lock before queueing a chunk read.
	if !s.hasReader || s.reader != reader {
		return &progress{kind: progressDone, done: ErrResult(detachedError())}
	}
	s.disturbed = true
	s.reading = append(s.reading, ticket)
	return &progress{kind: progressRead, reader: reader}
}

func (s *stream) startNext(ticket, iterID uint64) *progress {
	// End the stream when the iterator is unknown or finished, otherwise queue a
	// read for the ticket.
	it, ok := s.iters[iterID]
	if !ok || it.finished {
		s.markEnded()
		return &progress{kind: progressDone, done: OkResult(stepObject(UndefinedValue(), true))}
	}
	s.disturbed = true
	s.reading = append(s.reading, ticket)
	return &progress{kind: progressRead, reader: it.reader, hasIter: true, iter: iterID}
}

func (s *stream) startReturn(iterID uint64) *progress {
	// End the stream when the iterator is unknown or finished.
	it, ok := s.iters[iterID]
	if !ok || it.finished {
		s.markEnded()
		return &progress{kind: progressDone, done: OkResult(stepObject(UndefinedValue(), true))}
	}
	it.finished = true
	reader := it.reader
	cancelled := s.cancel(UndefinedValue())
	s.release(reader)
	if cancelled.IsErr() {
		return &progress{kind: progressDone, done: cancelled}
	}
	return &progress{kind: progressDone, done: OkResult(stepObject(UndefinedValue(), true))}
}

func (s *stream) cancel(reason HostValue) HostResult {
	// Mark disturbed and close readable streams, forwarding cancel to the body.
	s.disturbed = true
	switch s.flow {
	case flowClosed:
		s.markEnded()
		return OkResult(UndefinedValue())
	case flowErrored:
		return ErrResult(s.flowErr)
	default:
		s.flow = flowClosed
		s.stash = nil
		s.markEnded()
		s.body.Cancel(reason)
		s.wake()
		return OkResult(UndefinedValue())
	}
}

func (s *stream) release(reader uint64) {
	// Detach reader, record open release for reader.closed, and fail pending reads.
	if !s.hasReader || s.reader != reader {
		return
	}
	s.hasReader = false
	s.reader = 0
	if s.flow == flowReadable {
		s.releasedOpen[reader] = struct{}{}
	}

	// Compact reading queue in place while failing reads belonging to reader.
	kept := s.reading[:0]
	for _, ticket := range s.reading {
		p := s.started[ticket]
		if p != nil && p.kind == progressRead && p.reader == reader {
			s.started[ticket] = &progress{
				kind: progressDone,
				done: ErrResult(typeError("Invalid state: Releasing reader")),
			}
			continue
		}
		kept = append(kept, ticket)
	}
	s.reading = kept
	s.wake()
}

func (s *stream) attach() (uint64, *HostValue) {
	// Reject the attach when a reader already holds the stream.
	if s.hasReader {
		errVal := lockedError()
		return 0, &errVal
	}
	id := s.allocID()
	s.hasReader = true
	s.reader = id
	return id, nil
}

// runOp enqueues, starts, and pumps an operation to completion.
func (h *streamHandle) runOp(ctx context.Context, epoch Epoch, op streamOp) HostResult {
	// Start the operation immediately at the current epoch.
	now := epoch.Load()
	h.mu.Lock()
	ticket := h.s.enqueue(now, op)
	h.s.startThrough(ticket)
	h.mu.Unlock()
	return h.pump(ctx, ticket)
}

func (h *streamHandle) pump(ctx context.Context, ticket uint64) HostResult {
	for {
		// Inspect current progress under the lock.
		h.mu.Lock()
		p := h.s.started[ticket]
		if p != nil && p.kind == progressDone {
			res := p.done
			delete(h.s.started, ticket)
			h.mu.Unlock()
			return res
		}
		if len(h.s.reading) == 0 || h.s.reading[0] != ticket || h.s.pulling {
			ch := h.s.notify
			h.mu.Unlock()
			select {
			case <-ch:
				continue
			case <-ctx.Done():
				h.abandon(ticket)
				return ErrResult(typeError(ctx.Err().Error()))
			}
		}

		// Obtain the next chunk either from terminal flow state or by polling body unlocked.
		var chunk []byte
		var hasChunk bool
		var errReason *HostValue
		switch h.s.flow {
		case flowClosed:
			// Clean EOF.
		case flowErrored:
			e := h.s.flowErr
			errReason = &e
		case flowReadable:
			if len(h.s.stash) > 0 {
				// Serve a chunk pulled for a read that settled before it arrived.
				chunk, hasChunk = h.s.stash[0], true
				h.s.stash = dropFront(h.s.stash, 1)
				break
			}
			h.s.pulling = true
			body := h.s.body
			h.mu.Unlock()
			chunk, hasChunk, errReason = body.NextChunk(ctx)
			h.mu.Lock()
			h.s.pulling = false
			if h.s.flow != flowReadable {
				// The stream was cancelled while the pull was in flight: the
				// body was told no chunk is read after this, so drop the
				// result and settle from the closed state instead.
				h.s.wake()
				h.mu.Unlock()
				continue
			}
			if errReason != nil {
				h.s.flow = flowErrored
				h.s.flowErr = *errReason
			} else if !hasChunk {
				h.s.flow = flowClosed
			}

			// Re-check whether ticket was completed (e.g. by releaseLock)
			// while unlocked; keep a pulled chunk for the next read.
			p = h.s.started[ticket]
			if p == nil || p.kind == progressDone {
				if hasChunk {
					h.s.stash = append([][]byte{chunk}, h.s.stash...)
				}
				h.s.wake()
				h.mu.Unlock()
				continue
			}
		}

		// Apply chunk or terminal outcome to this operation's progress.
		done, finished := h.s.applyChunk(p, chunk, hasChunk, errReason)
		if !finished {
			h.mu.Unlock()
			continue
		}
		if len(h.s.reading) > 0 && h.s.reading[0] == ticket {
			h.s.reading = dropFront(h.s.reading, 1)
		}
		h.s.started[ticket] = &progress{kind: progressDone, done: done}
		h.s.wake()
		h.mu.Unlock()
	}
}

// abandon forgets a started call whose caller stopped waiting (its context
// ended), so it no longer holds its place at the front of the read queue.
func (h *streamHandle) abandon(ticket uint64) {
	// Forget the ticket and wake the stream so the next reader can proceed.
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.s.started, ticket)
	for i, t := range h.s.reading {
		if t == ticket {
			h.s.reading = append(h.s.reading[:i:i], h.s.reading[i+1:]...)
			break
		}
	}
	h.s.wake()
}

func (s *stream) applyChunk(p *progress, chunk []byte, hasChunk bool, errReason *HostValue) (HostResult, bool) {
	// Accumulate bytes for whole-body consumers or settle single-chunk reads.
	// p is a started consume or read; settled calls never reach here.
	if p.kind == progressConsume {
		if errReason != nil {
			s.markEnded()
			return ErrResult(*errReason), true
		}
		if hasChunk {
			p.buf = append(p.buf, chunk...)
			return HostResult{}, false
		}
		s.markEnded()
		buf := p.buf
		p.buf = nil
		return consumeBody(p.consume, buf), true
	}
	var res HostResult
	if errReason != nil {
		res = ErrResult(*errReason)
	} else if hasChunk {
		res = OkResult(stepObject(BytesValue(chunk), false))
	} else {
		s.markEnded()
		res = OkResult(stepObject(UndefinedValue(), true))
	}

	// An iterator's step that ends the body (done or error) finishes the
	// iterator and lets go of its reader.
	if !hasChunk && p.hasIter {
		if it, ok := s.iters[p.iter]; ok {
			it.finished = true
			s.release(it.reader)
		}
	}
	return res, true
}

func (h *streamHandle) waitClosed(ctx context.Context, reader uint64, attached bool) HostResult {
	// Reject immediately if the reader was already detached when closed was accessed.
	if !attached {
		return ErrResult(releasedError())
	}
	for {
		h.mu.Lock()
		if (!h.s.hasReader || h.s.reader != reader) && h.s.wasReleasedOpen(reader) {
			h.mu.Unlock()
			return ErrResult(releasedError())
		}
		switch h.s.flow {
		case flowClosed:
			h.mu.Unlock()
			return OkResult(UndefinedValue())
		case flowErrored:
			e := h.s.flowErr
			h.mu.Unlock()
			return ErrResult(e)
		default:
			ch := h.s.notify
			h.mu.Unlock()
			select {
			case <-ch:
			case <-ctx.Done():
				return ErrResult(typeError(ctx.Err().Error()))
			}
		}
	}
}

func (s *stream) wasReleasedOpen(reader uint64) bool {
	_, ok := s.releasedOpen[reader]
	return ok
}

func consumeBody(kind consumeKind, buf []byte) HostResult {
	switch kind {
	case consumeBytes, consumeArrayBuffer:
		return OkResult(BytesValue(buf))
	case consumeText:
		return OkResult(StringValue(DecodeUTF8(buf)))
	case consumeJSON:
		return ParseJSON(DecodeUTF8(buf))
	default:
		return OkResult(BytesValue(buf))
	}
}

// endedBody is a placeholder HttpBody with no chunks used during teeing.
type endedBody struct{}

// NextChunk reports that the stream ended and has no more chunks.
func (endedBody) NextChunk(context.Context) ([]byte, bool, *HostValue) { return nil, false, nil }

// Cancel ignores a cancel on a stream that already ended.
func (endedBody) Cancel(HostValue) {}

// teeState splits one HttpBody into two independent halves for Response.clone().
type teeState struct {
	mu        sync.Mutex
	source    HttpBody
	queued    [2][][]byte
	cancelled [2]bool
	ended     bool
	endErr    *HostValue
	pulling   bool
	notify    chan struct{}
}

func newTeeState(source HttpBody) *teeState {
	return &teeState{
		source: source,
		notify: make(chan struct{}),
	}
}

func (t *teeState) wake() {
	close(t.notify)
	t.notify = make(chan struct{})
}

type halfBody struct {
	tee  *teeState
	side int
}

// NextChunk returns the next chunk for this half of the tee.
func (h *halfBody) NextChunk(ctx context.Context) ([]byte, bool, *HostValue) {
	side := h.side
	other := 1 - side
	for {
		// Serve any chunk already buffered for this side or terminal source state.
		h.tee.mu.Lock()
		if len(h.tee.queued[side]) > 0 {
			chunk := h.tee.queued[side][0]
			h.tee.queued[side] = dropFront(h.tee.queued[side], 1)
			h.tee.mu.Unlock()
			return chunk, true, nil
		}
		if h.tee.ended {
			errVal := h.tee.endErr
			h.tee.mu.Unlock()
			return nil, false, errVal
		}
		if h.tee.pulling {
			ch := h.tee.notify
			h.tee.mu.Unlock()
			select {
			case <-ch:
				continue
			case <-ctx.Done():
				errVal := typeError(ctx.Err().Error())
				return nil, false, &errVal
			}
		}

		// Pull the next chunk from source without holding tee.mu.
		h.tee.pulling = true
		source := h.tee.source
		h.tee.mu.Unlock()

		chunk, ok, errReason := source.NextChunk(ctx)

		// Record the result for both halves and wake any waiting sibling.
		h.tee.mu.Lock()
		h.tee.pulling = false
		if errReason != nil {
			h.tee.ended = true
			copied := *errReason
			h.tee.endErr = &copied
			h.tee.wake()
			h.tee.mu.Unlock()
			return nil, false, &copied
		}
		if !ok {
			h.tee.ended = true
			h.tee.wake()
			h.tee.mu.Unlock()
			return nil, false, nil
		}
		if !h.tee.cancelled[other] {
			dup := make([]byte, len(chunk))
			copy(dup, chunk)
			h.tee.queued[other] = append(h.tee.queued[other], dup)
		}
		h.tee.wake()
		h.tee.mu.Unlock()
		return chunk, true, nil
	}
}

// Cancel cancels this half of the tee.
func (h *halfBody) Cancel(reason HostValue) {
	// Cancel the underlying source only once both halves have been cancelled.
	h.tee.mu.Lock()
	h.tee.cancelled[h.side] = true
	h.tee.queued[h.side] = nil
	shouldCancel := h.tee.cancelled[0] && h.tee.cancelled[1] && !h.tee.ended
	if shouldCancel {
		h.tee.ended = true
		h.tee.wake()
	}
	source := h.tee.source
	h.tee.mu.Unlock()
	if shouldCancel {
		source.Cancel(reason)
	}
}
