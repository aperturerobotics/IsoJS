package hostfunc

import (
	"math"
	"slices"
	"sync"

	psstrings "github.com/aperturerobotics/isojs/strings"
)

// response-stream.go is the body of a streaming response, ported from
// psychoscript 0.9.0's streaming.rs: who holds the body (a reader, an
// iterator or a whole-body method), the calls waiting on its chunks, and
// when the program saw it end.
//
// Every operation the program starts takes effect at the call, so locked
// and bodyUsed change right away; the call's result is a Task the run polls.
// Calls that need chunks wait in reading and are served in order: only the
// front one polls the body, and each answer wakes the rest.

// consumerReader is the reader a whole-body method holds the body as.
const consumerReader uint64 = math.MaxUint64

// flowState is how far the body got: still readable, at its end, or failed.
type flowState uint8

const (
	flowReadable flowState = iota
	flowClosed
	flowErrored
)

// consumeKind is the whole-body method a consume call answers for.
type consumeKind uint8

const (
	consumeText consumeKind = iota
	consumeJSON
	consumeBytes
	consumeArrayBuffer
)

// opKind is an operation the program starts on the body.
type opKind uint8

const (
	// opConsume reads the whole body for a method such as text().
	opConsume opKind = iota
	// opRead reads one chunk for a reader.
	opRead
	// opCancelReader cancels the body through a reader.
	opCancelReader
	// opCancelStream cancels the body through body.cancel().
	opCancelStream
	// opNext reads one chunk for an iterator.
	opNext
	// opReturn ends an iterator, cancelling the body.
	opReturn
)

// streamOp is an operation and its operand: the reader or iterator id, the
// consume kind, or the cancel reason.
type streamOp struct {
	kind    opKind
	consume consumeKind
	id      uint64
	reason  HostValue
}

// progressKind is where a started call is.
type progressKind uint8

const (
	// progressDone has its result.
	progressDone progressKind = iota
	// progressRead waits for one chunk.
	progressRead
	// progressConsume gathers the whole body.
	progressConsume
)

// progress is a started call: its result once done, or what it reads for.
type progress struct {
	kind progressKind
	done HostResult
	// reader is the reader a read is for.
	reader uint64
	// iter is the iterator a read steps, or zero.
	iter    uint64
	consume consumeKind
	buf     []byte
}

// iterState is an iterator over the body: its reader, and whether it ended.
type iterState struct {
	reader   uint64
	finished bool
}

// stream is a response body as the program reads it. Its fields are guarded
// by mu; reader is zero when no one holds the body.
type stream struct {
	mu        sync.Mutex
	body      chunkSource
	flow      flowState
	flowErr   HostValue
	disturbed bool
	reader    uint64
	nextID    uint64
	started   map[uint64]*progress
	// reading is the started calls waiting for chunks, served in order.
	reading []uint64
	iters   map[uint64]*iterState
	// releasedOpen is the readers released while the stream was still
	// readable, whose closed rejects.
	releasedOpen []uint64
	wakes        []func()
	// ended is whether the program saw the body end, as the reference tracks
	// it: a read or an iterator's step came back done, a body method settled
	// after it could read the body, or a cancel or an iterator's return went
	// through. Until then a suspend reaching it is refused.
	ended bool
	// guards block a suspend until the program sees the body end.
	guards []*SuspendGuard
}

func newStream(body chunkSource) *stream {
	return &stream{
		body:    body,
		started: map[uint64]*progress{},
		iters:   map[uint64]*iterState{},
	}
}

func typeError(message string) HostValue {
	return ErrorValue(NamedHostError("TypeError", message))
}

func lockedError() HostValue { return typeError("Invalid state: ReadableStream is locked") }

func releasedError() HostValue { return typeError("Invalid state: Reader released") }

func detachedError() HostValue {
	return typeError("Invalid state: The reader is not attached to a stream")
}

// unsupported is what a response offers that needs a Blob, FormData or
// WritableStream, none of which this runtime has.
func unsupported(name string) HostValue {
	return typeError(name + " is not supported in this runtime; read the body with bytes(), text() or arrayBuffer().")
}

// step is an iteration result.
func step(value HostValue, done bool) HostValue {
	return ObjectValue(
		HostProperty{Key: NewHostString("value"), Value: value},
		HostProperty{Key: NewHostString("done"), Value: BoolValue(done)},
	)
}

// markEnded marks the body ended for the program, releasing the guards of
// its functions: it can deliver no more data.
func (s *stream) markEnded() {
	s.ended = true
	for _, g := range s.guards {
		g.Release()
	}
	s.guards = nil
}

// tee splits the body in two for a clone of the response, each half getting
// every chunk. Only an untouched body can be.
func (s *stream) tee() (*stream, *HostValue) {
	if s.disturbed || s.reader != 0 {
		e := typeError("Body is disturbed or locked")
		return nil, &e
	}
	t := &tee{source: s.body}
	s.body = half{t: t, side: 0}
	return newStream(half{t: t, side: 1}), nil
}

func (s *stream) id() uint64 {
	s.nextID++
	return s.nextID
}

// wake wakes every call waiting on the stream.
func (s *stream) wake() {
	wakes := s.wakes
	s.wakes = nil
	for _, w := range wakes {
		w()
	}
}

// start starts operation op as call ticket.
func (s *stream) start(ticket uint64, op streamOp) {
	s.started[ticket] = s.startProgress(ticket, op)
	s.wake()
}

// startProgress is where op is once started.
func (s *stream) startProgress(ticket uint64, op streamOp) *progress {
	done := func(r HostResult) *progress { return &progress{kind: progressDone, done: r} }
	switch op.kind {
	case opConsume:
		switch {
		case s.disturbed:
			// The reference marks the body read when a body method could
			// read it: it wasn't locked.
			if s.reader == 0 {
				s.markEnded()
			}
			return done(ErrResult(typeError("Body already used")))
		case s.reader != 0:
			return done(ErrResult(lockedError()))
		}
		s.reader = consumerReader
		s.disturbed = true
		s.reading = append(s.reading, ticket)
		return &progress{kind: progressConsume, consume: op.consume}
	case opRead:
		if s.reader != op.id {
			return done(ErrResult(detachedError()))
		}
		s.disturbed = true
		s.reading = append(s.reading, ticket)
		return &progress{kind: progressRead, reader: op.id}
	case opCancelReader:
		if s.reader != op.id {
			return done(ErrResult(detachedError()))
		}
		return done(s.cancel(op.reason))
	case opCancelStream:
		if s.reader != 0 {
			return done(ErrResult(lockedError()))
		}
		return done(s.cancel(op.reason))
	case opNext:
		if it := s.iters[op.id]; it != nil && !it.finished {
			s.disturbed = true
			s.reading = append(s.reading, ticket)
			return &progress{kind: progressRead, reader: it.reader, iter: op.id}
		}
		s.markEnded()
		return done(OkResult(step(UndefinedValue(), true)))
	default:
		if it := s.iters[op.id]; it != nil && !it.finished {
			it.finished = true
			r := s.cancel(UndefinedValue())
			s.release(it.reader)
			if !r.IsErr() {
				r = OkResult(step(UndefinedValue(), true))
			}
			return done(r)
		}
		s.markEnded()
		return done(OkResult(step(UndefinedValue(), true)))
	}
}

// cancel cancels the body with reason.
func (s *stream) cancel(reason HostValue) HostResult {
	// A settled stream answers from its state; an open one closes.
	s.disturbed = true
	switch s.flow {
	case flowClosed:
		s.markEnded()
		return OkResult(UndefinedValue())
	case flowErrored:
		return ErrResult(s.flowErr)
	}
	s.flow = flowClosed
	s.markEnded()
	s.body.cancel(reason)
	s.wake()
	return OkResult(UndefinedValue())
}

// release detaches reader, failing the reads it still waits on.
func (s *stream) release(reader uint64) {
	// Let go of the stream, then fail the reads the reader left waiting.
	if s.reader != reader {
		return
	}
	s.reader = 0
	if s.flow == flowReadable {
		s.releasedOpen = append(s.releasedOpen, reader)
	}
	s.reading = slices.DeleteFunc(s.reading, func(t uint64) bool {
		p := s.started[t]
		if p == nil || p.kind != progressRead || p.reader != reader {
			return false
		}
		s.started[t] = &progress{kind: progressDone, done: ErrResult(typeError("Invalid state: Releasing reader"))}
		return true
	})
	s.wake()
}

// attach makes a new reader hold the body.
func (s *stream) attach() (uint64, *HostValue) {
	if s.reader != 0 {
		e := lockedError()
		return 0, &e
	}
	s.reader = s.id()
	return s.reader, nil
}

// pump drives started call ticket: the front call of reading polls the body
// for itself, and the rest wait their turn.
func (s *stream) pump(ticket uint64, wake func()) (HostResult, bool) {
	for {
		p := s.started[ticket]
		if p.kind == progressDone {
			delete(s.started, ticket)
			return p.done, true
		}
		if len(s.reading) == 0 || s.reading[0] != ticket {
			s.wakes = append(s.wakes, wake)
			return HostResult{}, false
		}

		// Take the next chunk, or how the body ended.
		var c chunk
		switch s.flow {
		case flowClosed:
			c = chunk{end: true}
		case flowErrored:
			e := s.flowErr
			c = chunk{err: &e}
		default:
			got, ok := s.body.poll(wake)
			if !ok {
				return HostResult{}, false
			}
			c = got
			switch {
			case c.end:
				s.flow = flowClosed
			case c.err != nil:
				s.flow, s.flowErr = flowErrored, *c.err
			}
		}

		// A consume gathers chunks until the end; a read takes one.
		var r HostResult
		var ended bool
		if p.kind == progressConsume {
			switch {
			case c.isData():
				p.buf = append(p.buf, c.data...)
				continue
			case c.end:
				ended, r = true, consumed(p.consume, p.buf)
			default:
				ended, r = true, ErrResult(*c.err)
			}
		} else {
			ended = c.end
			switch {
			case c.isData():
				r = OkResult(step(HostValue{Kind: HostBytes, BytesVal: c.data}, false))
			case c.end:
				r = OkResult(step(UndefinedValue(), true))
			default:
				r = ErrResult(*c.err)
			}
			// An iterator whose read ended lets go of the body. As in the
			// reference this happens before the call leaves reading.
			if !c.isData() && p.iter != 0 {
				if it := s.iters[p.iter]; it != nil {
					it.finished = true
					s.release(it.reader)
				}
			}
		}
		if ended {
			s.markEnded()
		}
		if len(s.reading) != 0 {
			s.reading = s.reading[1:]
		}
		s.started[ticket] = &progress{kind: progressDone, done: r}
		s.wake()
	}
}

// consumed is what a whole-body method answers with the body.
func consumed(kind consumeKind, buf []byte) HostResult {
	switch kind {
	case consumeText:
		return OkResult(StringValue(decodeBody(buf)))
	case consumeJSON:
		return ParseJSON(decodeBody(buf))
	}
	if buf == nil {
		buf = []byte{}
	}
	return OkResult(HostValue{Kind: HostBytes, BytesVal: buf})
}

// decodeBody decodes a body as Response.text does: bad sequences replaced
// and a leading byte order mark dropped.
func decodeBody(buf []byte) string {
	if len(buf) >= 3 && buf[0] == 0xEF && buf[1] == 0xBB && buf[2] == 0xBF {
		buf = buf[3:]
	}
	return psstrings.LossyUTF8(buf)
}

// streamCall is a call on a stream: its task polls the stream's pump.
type streamCall struct {
	s      *stream
	ticket uint64
}

// Poll pumps the stream for the call.
func (c *streamCall) Poll(wake func()) (HostResult, bool) {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	return c.s.pump(c.ticket, wake)
}

// call starts op on s now, as the reference's response methods do, and
// returns the task that answers it.
func (s *stream) call(op streamOp) Task {
	// Start op under a fresh ticket.
	s.mu.Lock()
	defer s.mu.Unlock()
	ticket := s.id()
	s.start(ticket, op)
	return &streamCall{s: s, ticket: ticket}
}

// closedTask is a reader's closed: it settles once the stream closes or
// fails while the reader holds it, and fails once the reader lets go of a
// stream still readable, or at once when it had let go when closed was
// first read.
type closedTask struct {
	s        *stream
	reader   uint64
	attached bool
}

// Poll answers closed from the stream's state.
func (c *closedTask) Poll(wake func()) (HostResult, bool) {
	// Fail when the reader had let go, settle when the stream did, else wait.
	if !c.attached {
		return ErrResult(releasedError()), true
	}
	s := c.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reader != c.reader && slices.Contains(s.releasedOpen, c.reader) {
		return ErrResult(releasedError()), true
	}
	switch s.flow {
	case flowClosed:
		return OkResult(UndefinedValue()), true
	case flowErrored:
		return ErrResult(s.flowErr), true
	}
	s.wakes = append(s.wakes, wake)
	return HostResult{}, false
}
