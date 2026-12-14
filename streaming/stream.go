package streaming

import (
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

// endedBody is a placeholder HttpBody with no chunks used during teeing.
type endedBody struct{}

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

type halfBody struct {
	tee  *teeState
	side int
}
