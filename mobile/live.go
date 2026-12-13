package mobile

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/aperturerobotics/isojs/core"
	"github.com/aperturerobotics/isojs/mobile/gpu"
)

// LiveExit describes why a LiveRun terminated.
type LiveExit uint8

const (
	// LiveExitCompleted is a program that returned.
	LiveExitCompleted LiveExit = iota
	// LiveExitInterrupted is a run the app stopped.
	LiveExitInterrupted
	// LiveExitFailed is a program that failed, or went over its slice budget.
	LiveExitFailed
)

// liveInboxSize is how many delivered messages a live run holds before Deliver refuses more.
const liveInboxSize = 16

// defaultSliceBudgetMs is the slice budget of LiveOptions that leave it 0.
const defaultSliceBudgetMs = 50

// maxSliceBudgetMs caps LiveOptions.SliceBudgetMs at one year, far inside time.Duration's
// int64 nanoseconds.
const maxSliceBudgetMs = 365 * 24 * 60 * 60 * 1000

// hostWatchPollInterval is the minimum interval Watch reschedules while host code is running.
const hostWatchPollInterval = 5 * time.Millisecond

// maxSleepDuration caps a single sleep timer to avoid int64 time.Duration overflow.
const maxSleepDuration = time.Duration(math.MaxInt64)

// snapshotFormat names the bytes LiveRun.Snapshot returns.
const (
	snapshotFormat  = "isojs-live"
	snapshotVersion = 1
)

// errInterrupted is what a host call fails with once the run is stopping: the program
// unwinds, and the run reports why it stopped rather than this error.
var errInterrupted = core.Failure{Kind: "Interrupted", Message: "the live run was interrupted"}

// LiveHandler receives lifecycle and post callbacks from a running LiveRun, on the run's
// goroutine. OnPosts gets the JSON posts of one wake-up of the program together, as a JSON
// array, as soon as it waits again; with an encoder, OnPostsBytes gets each post's bytes
// instead. OnExit is called once, after the last posts.
type LiveHandler interface {
	OnPosts(postsJSON string)
	OnPostsBytes(postsBytes []byte)
	OnExit(exit LiveExit, err *IsoJSError)
}

// LiveWarningHandler is a LiveHandler that is also told of warnings: a fetch the run's
// capability denied (once, as the program gets its error).
type LiveWarningHandler interface {
	OnWarning(message string)
}

// LiveGpuCanvasHandler is a LiveHandler that is also told of its GPU canvases' states: the
// canvas key, or nil for every GPU canvas of the run.
type LiveGpuCanvasHandler interface {
	OnGpuCanvas(key *string, state gpu.GpuCanvasState)
}

// LiveOptions configures a LiveRun started by Program.StartLive.
type LiveOptions struct {
	// HTTPSHosts is the https capability: the hosts __host.fetch may reach (exact names, "*."
	// suffixes, "*" for any, optionally with ":port"). Nil denies every fetch.
	HTTPSHosts []string
	// MaxHeapBytes caps the run's heap.
	MaxHeapBytes *uint64
	// ProgramLines identifies the program's own lines within the source.
	ProgramLines *ProgramLines
	// SliceBudgetMs is the longest the program may compute without waiting on its host; past
	// it the run ends with ErrorSliceBudget at its next host call. 0 means 50.
	SliceBudgetMs uint64
	// AllowLocalNetwork lets fetch also reach loopback, private and link-local addresses, and
	// plain http: to them, still only for HTTPSHosts (dev mode).
	AllowLocalNetwork bool
}

func (o LiveOptions) sliceBudgetMs() uint64 {
	if o.SliceBudgetMs == 0 {
		return defaultSliceBudgetMs
	}
	return o.SliceBudgetMs
}

// LiveContext is what an encoder's posts may do with their live run.
type LiveContext struct {
	run *LiveRun
}

// Deliver hands message to the run as if the app delivered it, and reports whether it was
// taken (false once the run has ended or its inbox is full).
func (c LiveContext) Deliver(message core.HostValue) bool {
	if c.run == nil {
		return false
	}
	return c.run.DeliverValue(message) == nil
}

// Interrupted reports whether the app paused or stopped the run: a wait on the run's
// goroutine should end then. The zero context has no run and reports false.
func (c LiveContext) Interrupted() bool {
	if c.run == nil {
		return false
	}
	return c.run.Interrupted() || c.run.isPaused()
}

// Wake wakes the run: its encoder's Due is called soon, on the run's goroutine.
func (c LiveContext) Wake() {
	if c.run == nil {
		return
	}
	c.run.woken.Store(true)
	c.run.wakeAll()
}

// PostLocation returns the line and column of the __host.post the run is handling, when the
// engine knows it.
func (c LiveContext) PostLocation() *core.Location {
	if c.run == nil {
		return nil
	}
	c.run.mu.Lock()
	defer c.run.mu.Unlock()
	if c.run.postAt == nil {
		return nil
	}
	at := *c.run.postAt
	return &at
}

// Handler returns the run's handler (call it on the run's goroutine), or nil without a run.
func (c LiveContext) Handler() LiveHandler {
	if c.run == nil {
		return nil
	}
	return c.run.handler
}

// OnGpuCanvas tells the run's handler of a GPU canvas's state, when it is a
// LiveGpuCanvasHandler.
func (c LiveContext) OnGpuCanvas(key *string, state gpu.GpuCanvasState) {
	if c.run == nil {
		return
	}
	if h, ok := c.run.handler.(LiveGpuCanvasHandler); ok {
		h.OnGpuCanvas(key, state)
	}
}

// Gpu adapts the context to gpu.LiveContext, for a gpu.LiveGpu an encoder's posts keep.
func (c LiveContext) Gpu() gpu.LiveContext {
	return gpuContext{c}
}

// gpuContext is a LiveContext as gpu.LiveContext, whose Deliver reports nothing.
type gpuContext struct {
	LiveContext
}

func (g gpuContext) Deliver(message core.HostValue) {
	g.LiveContext.Deliver(message)
}

// why is what ended a run early, in the order it was asked.
type why uint8

const (
	whyNone why = iota
	whyOverrun
	whyStop
)

// fetchSlot is one fetch's result, filled by its worker.
type fetchSlot struct {
	done   bool
	value  core.HostValue
	reject *FetchRejection
	denied string
}

// LiveRun manages a background script execution started via Program.StartLive: the program
// talks to its host through the __host global (post, receive, sleep, now and fetch).
type LiveRun struct {
	compiled  core.Compiled
	inputName string
	inputJSON string
	input     core.HostValue
	handler   LiveHandler
	options   LiveOptions
	transport FetchTransport
	encoder   *ValueEncoder

	// posts is the encoder's posts, used under encMu; delivered holds messages the app
	// delivered that they haven't been told of (told as soon as encMu is free).
	posts    EncodePosts
	surfaces LiveSurfaces
	encMu    sync.Mutex

	thrown Thrown
	budget *FetchBudget
	hint   *HintSession
	ctx    context.Context
	cancel context.CancelFunc

	// interrupted is set by Stop or an encoder's RejectEnd: host calls fail and waits end.
	interrupted atomic.Bool
	woken       atomic.Bool
	done        chan struct{}

	mu        sync.Mutex
	ended     bool
	stopped   bool
	why       why
	endedErr  *IsoJSError
	delivered []core.HostValue
	queue     []core.HostValue
	outJSON   []string
	outBytes  [][]byte
	wake      chan struct{}
	postAt    *core.Location
	sleeps    map[string]float64
	sleepSeq  uint64
	fetching  int
	dueAt     time.Time
	dueArmed  bool

	// The clock: running time is offsetMs, plus the time since base unless paused.
	base       time.Time
	offsetMs   float64
	paused     bool
	pausedAt   time.Time
	pausedWall float64

	// The slice: the stretch of compute in progress, less the time spent in host code.
	busy       bool
	sliceStart time.Time
	armed      bool
	hostDepth  int
	hostSince  time.Time
	hostTime   time.Duration
}

// StartLiveRun validates inputJSON and launches a compiled program on a dedicated goroutine.
func StartLiveRun(
	compiled core.Compiled,
	inputName string,
	inputJSON string,
	handler LiveHandler,
	options LiveOptions,
	transport FetchTransport,
	encoder *ValueEncoder,
) (*LiveRun, *IsoJSError) {
	// Parse the initial input upfront so invalid JSON fails synchronously before starting.
	parsedInput, err := ParseInput(inputJSON)
	if err != nil {
		return nil, &IsoJSError{
			Kind:       ErrorInvalidInput,
			ReasonText: fmt.Sprintf("the input isn't JSON: %v", err),
		}
	}
	run := newLiveRun(compiled, inputName, inputJSON, parsedInput, handler, options, transport, encoder)
	go run.loop()
	return run, nil
}

// RestoreLiveRun continues a run from the bytes of LiveRun.Snapshot, with the compiled
// program, input name and encoder it started with. Its input, running time, pending sleeps
// and encoder state come back; the program runs again from its start, and its first receive
// gets {type: "resumed", pausedMs} with the time since it paused. Messages delivered but not
// yet received don't come back. Bytes that aren't a snapshot fail with ErrorSnapshot.
func RestoreLiveRun(
	snapshot []byte,
	compiled core.Compiled,
	inputName string,
	handler LiveHandler,
	options LiveOptions,
	transport FetchTransport,
	encoder *ValueEncoder,
) (*LiveRun, *IsoJSError) {
	state, perr := decodeSnapshot(snapshot)
	if perr != nil {
		return nil, perr
	}
	parsedInput, err := ParseInput(state.Input)
	if err != nil {
		return nil, snapshotError(fmt.Sprintf("the snapshot's input isn't JSON: %v", err))
	}
	run := newLiveRun(compiled, inputName, state.Input, parsedInput, handler, options, transport, encoder)
	run.offsetMs = state.Clock
	for key, deadline := range state.Sleeps {
		run.sleeps[key] = deadline
	}
	if run.posts != nil && len(state.Encoder) > 0 {
		saved, err := ParseInput(string(state.Encoder))
		if err != nil {
			return nil, snapshotError(fmt.Sprintf("the snapshot's encoder state isn't JSON: %v", err))
		}
		run.posts.Load(core.Data{Value: saved})
	}
	run.greet(math.Max(0, wallMs()-state.PausedAt))
	go run.loop()
	return run, nil
}

func newLiveRun(
	compiled core.Compiled,
	inputName string,
	inputJSON string,
	input core.HostValue,
	handler LiveHandler,
	options LiveOptions,
	transport FetchTransport,
	encoder *ValueEncoder,
) *LiveRun {
	ctx, cancel := context.WithCancel(context.Background())
	reporter, _ := handler.(HintReporter)
	run := &LiveRun{
		compiled:  compiled,
		inputName: inputName,
		inputJSON: inputJSON,
		input:     input,
		handler:   handler,
		options:   options,
		transport: transport,
		encoder:   encoder,
		budget:    NewFetchBudget(),
		hint:      NewHintSession(reporter),
		ctx:       ctx,
		cancel:    cancel,
		done:      make(chan struct{}),
		wake:      make(chan struct{}),
		sleeps:    map[string]float64{},
		base:      time.Now(),
	}
	// The encoder's posts start with the run, so the app can attach surfaces at once.
	if encoder != nil {
		run.posts = encoder.Live(LiveContext{run: run})
		run.surfaces = run.posts.Surfaces()
	}
	return run
}

// loop runs the program, then hands over what the posts still hold and reports the exit.
func (l *LiveRun) loop() {
	defer close(l.done)
	l.computing()
	outcome := l.runtime().Execute(l.compiled)

	l.mu.Lock()
	l.busy = false
	endedErr, stopped, overran := l.endedErr, l.stopped, l.why == whyOverrun
	l.mu.Unlock()

	exit, exitErr := LiveExitCompleted, (*IsoJSError)(nil)
	switch {
	case endedErr != nil:
		exit, exitErr = LiveExitFailed, endedErr
	case stopped:
		exit = LiveExitInterrupted
	case overran && outcome.Diagnostic != nil:
		// The engine can't stop a program while it computes: an overrun ends the run at its
		// next host call. A program that returned meanwhile completed.
		budget := l.options.sliceBudgetMs()
		exit, exitErr = LiveExitFailed, &IsoJSError{
			Kind:       ErrorSliceBudget,
			ReasonText: fmt.Sprintf("the program computed for more than %d ms without waiting", budget),
			BudgetMs:   budget,
		}
	case outcome.Diagnostic != nil:
		exitErr = FromDiagnostic(outcome.Diagnostic, nil, l.options.MaxHeapBytes)
		l.thrown.Name(exitErr)
		exit = LiveExitFailed
	}

	// The final view is never lost: what an encoder holds back goes out, unless the app
	// stopped the run, which drops it.
	if exit != LiveExitInterrupted {
		l.takeHeld(true)
	}
	l.handOver()
	l.end()
	if l.handler != nil {
		l.handler.OnExit(exit, exitErr)
	}
}

// end marks the run ended, ends the encoder's posts, and wakes anything still waiting.
func (l *LiveRun) end() {
	if enc := l.lockEncoder(); enc != nil {
		enc.Ended()
		l.encMu.Unlock()
	}
	l.mu.Lock()
	l.ended = true
	l.sleeps = map[string]float64{}
	l.queue = nil
	l.mu.Unlock()
	l.cancel()
	l.wakeAll()
}

// runtime configures the VM with the input global, __host, and the run's limits.
func (l *LiveRun) runtime() *core.RuntimeBuilder {
	rt := core.NewRuntime().
		WithGlobals(func(_ *core.Run) []core.NamedGlobal {
			return []core.NamedGlobal{
				{Name: l.inputName, Value: core.FunctionValue(l.hostInput)},
				{Name: "__host", Value: core.ObjectValue(
					core.HostField{Key: "post", Value: core.FunctionValue(l.hostPost)},
					core.HostField{Key: "receive", Value: core.FunctionValue(l.hostReceive)},
					core.HostField{Key: "sleep", Value: core.FunctionValue(l.hostSleep)},
					core.HostField{Key: "now", Value: core.FunctionValue(l.hostNow)},
					core.HostField{Key: "fetch", Value: core.FunctionValue(l.hostFetch)},
				)},
			}
		})
	limits := core.Limits{MaxHeapBytes: l.options.MaxHeapBytes}
	if l.encoder != nil {
		limits.MaxValueDepth = l.encoder.MaxValueDepth()
		rt = rt.WithTranslate(core.Translate{Functions: core.TranslateMark})
	}
	rt = rt.WithLimits(limits)
	if l.options.ProgramLines != nil {
		rt = rt.WithProgramLines(l.options.ProgramLines.First, l.options.ProgramLines.Last)
	}
	return rt
}

// ---------- host functions ----------

func (l *LiveRun) hostInput(args []core.HostValue, _ *core.CallContext) (core.HostValue, error) {
	if err := l.check(); err != nil {
		return core.Undefined(), err
	}
	l.computing()
	defer l.enterHost()()
	if err := l.unmarked(args, 0, l.inputName); err != nil {
		return core.Undefined(), err
	}
	input := l.input.Clone()
	if enc := l.lockEncoder(); enc != nil {
		input = enc.Input(input)
		l.encMu.Unlock()
	}
	return input, nil
}

func (l *LiveRun) hostPost(args []core.HostValue, call *core.CallContext) (core.HostValue, error) {
	if err := l.check(); err != nil {
		return core.Undefined(), err
	}
	l.computing()
	defer l.enterHost()()
	if err := l.unmarked(args, 1, "__host.post"); err != nil {
		return core.Undefined(), err
	}
	var at *core.Location
	if call != nil && call.Location != nil {
		loc := *call.Location
		at = &loc
	}
	l.mu.Lock()
	l.postAt = at
	l.mu.Unlock()
	message := core.Undefined()
	if len(args) > 0 {
		message = args[0]
	}
	return l.post(message)
}

func (l *LiveRun) hostNow(args []core.HostValue, _ *core.CallContext) (core.HostValue, error) {
	if err := l.check(); err != nil {
		return core.Undefined(), err
	}
	l.computing()
	defer l.enterHost()()
	if err := l.unmarked(args, 0, "__host.now"); err != nil {
		return core.Undefined(), err
	}
	return core.NumberValue(l.nowMs()), nil
}

func (l *LiveRun) hostReceive(args []core.HostValue, _ *core.CallContext) (core.HostValue, error) {
	if err := l.unmarked(args, 0, "__host.receive"); err != nil {
		return core.Undefined(), err
	}
	defer l.enterHost()()
	for {
		if err := l.check(); err != nil {
			return core.Undefined(), err
		}
		l.mu.Lock()
		if !l.paused && len(l.queue) > 0 {
			message := l.queue[0]
			l.queue[0] = core.HostValue{}
			l.queue = l.queue[1:]
			if len(l.queue) == 0 {
				l.queue = nil
			}
			l.mu.Unlock()
			l.received(message)
			l.resolved()
			return message, nil
		}
		wake := l.wake
		l.mu.Unlock()
		l.flush()
		l.waiting()
		l.hint.Idle()
		<-wake
	}
}

// received tells the hint session of a frame and hands the encoder's bytes for message out
// with the next posts.
func (l *LiveRun) received(message core.HostValue) {
	if kind, ok := message.Get("type"); ok && kind.Kind == core.KindString && kind.Str == "frame" {
		var dt *float64
		if frame, ok := message.Get("frame"); ok {
			if d, ok := frame.Get("dt"); ok && d.Kind == core.KindNumber {
				v := d.Number
				dt = &v
			}
		}
		l.hint.Frame(dt)
	}
	if enc := l.lockEncoder(); enc != nil {
		bytes := enc.Received(message)
		l.encMu.Unlock()
		if len(bytes) > 0 {
			l.mu.Lock()
			l.outBytes = append(l.outBytes, bytes...)
			l.mu.Unlock()
		}
	}
}

func (l *LiveRun) hostSleep(args []core.HostValue, _ *core.CallContext) (core.HostValue, error) {
	if err := l.unmarked(args, 0, "__host.sleep"); err != nil {
		return core.Undefined(), err
	}
	ms := 0.0
	if len(args) > 0 && args[0].Kind == core.KindNumber && !math.IsNaN(args[0].Number) {
		ms = math.Max(args[0].Number, 0)
	}
	defer l.enterHost()()
	// A sleep is known by its place among the run's sleeps, so a restored run's sleeps take
	// their deadlines back.
	l.mu.Lock()
	l.sleepSeq++
	key := strconv.FormatUint(l.sleepSeq, 10)
	l.mu.Unlock()
	for {
		if err := l.check(); err != nil {
			l.mu.Lock()
			delete(l.sleeps, key)
			l.mu.Unlock()
			return core.Undefined(), err
		}
		l.mu.Lock()
		now := l.nowMsLocked()
		deadline, ok := l.sleeps[key]
		if !ok {
			deadline = now + ms
			l.sleeps[key] = deadline
		}
		if now >= deadline && !l.paused {
			delete(l.sleeps, key)
			l.mu.Unlock()
			l.resolved()
			return core.Undefined(), nil
		}
		paused := l.paused
		wake := l.wake
		l.mu.Unlock()
		l.flush()
		l.waiting()
		if paused {
			// No timer while paused: resuming wakes the sleep to wait out the rest.
			<-wake
			continue
		}
		timer := time.NewTimer(sleepDuration(deadline - now))
		select {
		case <-wake:
		case <-timer.C:
		}
		timer.Stop()
	}
}

func (l *LiveRun) hostFetch(args []core.HostValue, _ *core.CallContext) (core.HostValue, error) {
	if err := l.unmarked(args, 0, "__host.fetch"); err != nil {
		return core.Undefined(), err
	}
	defer l.enterHost()()
	var request *core.HostValue
	if len(args) > 0 {
		request = &args[0]
	}
	slot := l.startFetch(request)
	for {
		if err := l.check(); err != nil {
			return core.Undefined(), err
		}
		l.mu.Lock()
		if slot.done && !l.paused {
			result := *slot
			l.fetching--
			l.mu.Unlock()
			l.resolved()
			// A denied fetch reaches the program, and the app too, once.
			if result.denied != "" {
				if h, ok := l.handler.(LiveWarningHandler); ok {
					h.OnWarning(result.denied)
				}
			}
			if result.reject != nil {
				return core.Undefined(), core.Throw(result.reject.Value(&l.thrown))
			}
			return result.value, nil
		}
		wake := l.wake
		l.mu.Unlock()
		l.flush()
		l.waiting()
		<-wake
	}
}

// startFetch checks a fetch against the capability and budget and starts it on a worker
// goroutine; its result arrives in the slot (under mu), which wakes the run.
func (l *LiveRun) startFetch(request *core.HostValue) *fetchSlot {
	slot := &fetchSlot{}
	l.mu.Lock()
	l.fetching++
	l.mu.Unlock()
	finish := func(value core.HostValue, rej *FetchRejection) {
		l.mu.Lock()
		slot.done = true
		slot.value = value
		slot.reject = rej
		if denial, ok := rej.Denial(); ok {
			slot.denied = denial
		}
		l.mu.Unlock()
		l.wakeAll()
	}
	if l.options.HTTPSHosts == nil || l.transport == nil {
		finish(core.Undefined(), DeniedRejection("this widget has no https capability"))
		return slot
	}
	parsed, rej := ParseFetchRequest(request)
	if rej != nil {
		finish(core.Undefined(), rej)
		return slot
	}
	if rej := l.budget.Admit(); rej != nil {
		finish(core.Undefined(), rej)
		return slot
	}
	hosts := append([]string(nil), l.options.HTTPSHosts...)
	go func() {
		value, rej := PerformFetch(l.ctx, l.transport, hosts, l.options.AllowLocalNetwork, parsed, nil)
		l.budget.Release()
		finish(value, rej)
	}()
	return slot
}

// check fails a host call once the run is stopping or went over its slice budget.
func (l *LiveRun) check() error {
	if l.interrupted.Load() {
		return errInterrupted
	}
	l.mu.Lock()
	overran := l.why == whyOverrun
	l.mu.Unlock()
	if overran {
		return errInterrupted
	}
	return nil
}

// unmarked fails a call, with an encoder (functions crossing as markers), whose arguments
// from from on hold a function, as a function does without markers.
func (l *LiveRun) unmarked(args []core.HostValue, from int, label string) error {
	if l.encoder == nil {
		return nil
	}
	for i := from; i < len(args); i++ {
		if marked(args[i]) {
			return core.Throw(l.thrown.Function(label, i+1))
		}
	}
	return nil
}

// post queues a post and returns what the program's post call returns: undefined, or with
// an encoder what it says. An encoder's failure is thrown at the post.
func (l *LiveRun) post(message core.HostValue) (core.HostValue, error) {
	enc := l.lockEncoder()
	if enc == nil {
		text := core.Data{Value: message}.ToJSONString()
		l.mu.Lock()
		l.outJSON = append(l.outJSON, text)
		l.mu.Unlock()
		return core.Undefined(), nil
	}

	// Encode and inspect the next due deadline under one lock acquisition.
	bytes, ret, rej := enc.Post(message, time.Now())
	var nextDue time.Time
	var hasDue bool
	if rej == nil {
		nextDue, hasDue = enc.NextDue()
	}
	l.encMu.Unlock()

	// Report any rejection, arm the due timer, and buffer emitted bytes.
	if rej != nil {
		return core.Undefined(), l.reject(*rej)
	}
	if hasDue {
		l.scheduleDue(nextDue)
	}
	if len(bytes) > 0 {
		l.mu.Lock()
		l.outBytes = append(l.outBytes, bytes...)
		l.mu.Unlock()
	}
	return ret, nil
}

// reject is what a post throws for an encoder's rejection; a RejectEnd ends the run at once.
func (l *LiveRun) reject(r Reject) error {
	if r.Kind == RejectEnd {
		l.mu.Lock()
		if l.endedErr == nil {
			l.endedErr = refused(r.Failure)
		}
		l.mu.Unlock()
		l.interrupted.Store(true)
		l.wakeAll()
		return errInterrupted
	}
	thrown, _ := l.thrown.Throw(r, "__host.post")
	return core.Throw(thrown)
}

// lockEncoder locks the encoder's posts, tells them of the messages delivered since, and
// returns them; nil (and nothing locked) without an encoder.
func (l *LiveRun) lockEncoder() EncodePosts {
	if l.posts == nil {
		return nil
	}
	l.encMu.Lock()
	l.tellDelivered()
	return l.posts
}

// tellDelivered tells the encoder (encMu held) of the messages delivered since.
func (l *LiveRun) tellDelivered() {
	l.mu.Lock()
	delivered := l.delivered
	l.delivered = nil
	l.mu.Unlock()
	for _, m := range delivered {
		l.posts.Delivered(m)
	}
}

// scheduleDue arms the shared timer to wake the run when the encoder's next held-back post is due.
func (l *LiveRun) scheduleDue(at time.Time) {
	// Skip scheduling if the run has ended or an earlier wake is already armed.
	l.mu.Lock()
	if l.ended || (l.dueArmed && !l.dueAt.After(at)) {
		l.mu.Unlock()
		return
	}
	l.dueAt, l.dueArmed = at, true
	l.mu.Unlock()
	Schedule(at, DueFire(l))
}

// takeHeld moves the encoder's due posts, or with all every held-back one, into the outbox.
func (l *LiveRun) takeHeld(all bool) {
	if !all {
		l.woken.Store(false)
	}
	enc := l.lockEncoder()
	if enc == nil {
		return
	}

	// Drain due or all held posts and read the next deadline under one lock.
	var bytes [][]byte
	var nextDue time.Time
	var hasDue bool
	if all {
		bytes = enc.Release()
	} else {
		bytes = enc.Due(time.Now())
		nextDue, hasDue = enc.NextDue()
	}
	l.encMu.Unlock()

	// Buffer emitted bytes and arm the next due wake if needed.
	if len(bytes) > 0 {
		l.mu.Lock()
		l.outBytes = append(l.outBytes, bytes...)
		l.mu.Unlock()
	}
	if !all && hasDue {
		l.scheduleDue(nextDue)
	}
}

// flush hands the queued posts, and the encoder's held-back ones that are due, to the app.
func (l *LiveRun) flush() {
	l.takeHeld(false)
	l.handOver()
}

// handOver hands the queued posts to the app: JSON posts together as one JSON array, and
// each encoded post's bytes.
func (l *LiveRun) handOver() {
	l.mu.Lock()
	posts, bytes := l.outJSON, l.outBytes
	l.outJSON, l.outBytes = nil, nil
	l.mu.Unlock()
	if l.handler == nil {
		return
	}
	if len(posts) > 0 {
		l.handler.OnPosts("[" + strings.Join(posts, ",") + "]")
	}
	for _, b := range bytes {
		l.handler.OnPostsBytes(b)
	}
}

// ---------- time, waking and pause ----------

func (l *LiveRun) nowMs() float64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.nowMsLocked()
}

func (l *LiveRun) nowMsLocked() float64 {
	if l.paused {
		return l.offsetMs
	}
	return l.offsetMs + float64(time.Since(l.base))/float64(time.Millisecond)
}

func (l *LiveRun) isPaused() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.paused
}

// greet queues {type: "resumed", pausedMs} ahead of every other message.
func (l *LiveRun) greet(pausedMs float64) {
	l.mu.Lock()
	l.greetLocked(pausedMs)
	l.mu.Unlock()
}

// greetLocked prepends {type: "resumed", pausedMs} while l.mu is held.
func (l *LiveRun) greetLocked(pausedMs float64) {
	message := core.ObjectValue(
		core.HostField{Key: "type", Value: core.StringValue("resumed")},
		core.HostField{Key: "pausedMs", Value: core.NumberValue(math.Round(pausedMs))},
	)
	l.queue = append([]core.HostValue{message}, l.queue...)
}

// wakeAll wakes every host call the program waits on, to look again.
func (l *LiveRun) wakeAll() {
	l.mu.Lock()
	close(l.wake)
	l.wake = make(chan struct{})
	l.mu.Unlock()
}

// ---------- slices ----------

// computing starts a stretch of compute unless one is going.
func (l *LiveRun) computing() {
	l.mu.Lock()
	if !l.busy {
		l.startStretchLocked()
	}
	l.mu.Unlock()
}

// resolved starts a stretch: a waiting host call returned to the program.
func (l *LiveRun) resolved() {
	l.mu.Lock()
	l.startStretchLocked()
	l.mu.Unlock()
}

// waiting ends the stretch: the program waits on its host.
func (l *LiveRun) waiting() {
	l.mu.Lock()
	l.busy = false
	l.mu.Unlock()
}

func (l *LiveRun) startStretchLocked() {
	now := time.Now()
	l.busy = true
	l.sliceStart = now
	l.hostTime = 0
	if l.hostDepth > 0 {
		l.hostSince = now
	}
	if !l.armed && !l.ended {
		l.armed = true
		Schedule(now.Add(l.sliceBudget()), WatchFire(l))
	}
}

func (l *LiveRun) sliceBudget() time.Duration {
	return sliceBudget(l.options.sliceBudgetMs())
}

// sliceBudget converts a slice budget in milliseconds to a Duration, clamped to
// maxSliceBudgetMs so the multiply cannot wrap negative and now.Add(budget) stays in range.
func sliceBudget(ms uint64) time.Duration {
	return time.Duration(min(ms, maxSliceBudgetMs)) * time.Millisecond
}

// enterHost starts host code on the run's goroutine, whose time isn't the program's; call
// the function it returns as the host code ends.
func (l *LiveRun) enterHost() func() {
	l.mu.Lock()
	if l.hostDepth == 0 {
		l.hostSince = time.Now()
	}
	l.hostDepth++
	l.mu.Unlock()
	return func() {
		l.mu.Lock()
		l.hostDepth--
		if l.hostDepth == 0 {
			l.hostTime += time.Since(l.hostSince)
		}
		l.mu.Unlock()
	}
}

// Watch is the timer's slice budget check (Control): a stretch of compute past its budget,
// less the time spent in host code, ends the run at its next host call.
func (l *LiveRun) Watch() {
	l.mu.Lock()
	l.armed = false
	if !l.busy || l.ended || l.why != whyNone {
		l.mu.Unlock()
		return
	}
	now := time.Now()
	host := l.hostTime
	if l.hostDepth > 0 {
		host += now.Sub(l.hostSince)
	}
	vm := now.Sub(l.sliceStart) - host
	left := l.sliceBudget() - vm
	switch {
	case l.hostDepth > 0:
		l.armed = true
		Schedule(now.Add(max(left, hostWatchPollInterval)), WatchFire(l))
	case left > 0:
		l.armed = true
		Schedule(now.Add(left), WatchFire(l))
	default:
		l.why = whyOverrun
	}
	l.mu.Unlock()
}

// Due is the timer's call for the encoder's held-back posts that are due (Control): the run's
// waiting host call hands them over.
func (l *LiveRun) Due() {
	l.mu.Lock()
	l.dueArmed = false
	l.mu.Unlock()
	l.wakeAll()
}

// ---------- the app's calls ----------

// IsRunning reports whether the live run is going: not paused and not ended.
func (l *LiveRun) IsRunning() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return !l.ended && !l.paused
}

// Interrupted reports whether the live run was interrupted: stopped by the app, or ended at
// once by its encoder.
func (l *LiveRun) Interrupted() bool {
	return l.interrupted.Load()
}

// Deliver parses messageJSON and enqueues it for the live run (see DeliverValue).
func (l *LiveRun) Deliver(messageJSON string) error {
	message, err := ParseInput(messageJSON)
	if err != nil {
		return &IsoJSError{
			Kind:       ErrorInvalidInput,
			ReasonText: fmt.Sprintf("the message isn't JSON: %v", err),
		}
	}
	return l.DeliverValue(message)
}

// DeliverValue enqueues message for __host.receive, without JSON; it is held while paused.
// It fails once the run has ended or while its inbox is full.
func (l *LiveRun) DeliverValue(message core.HostValue) error {
	l.mu.Lock()
	if l.ended {
		l.mu.Unlock()
		return &IsoJSError{Kind: ErrorInvalidState, ReasonText: "the live run has ended"}
	}
	if len(l.queue) >= liveInboxSize {
		l.mu.Unlock()
		return &IsoJSError{Kind: ErrorInvalidState, ReasonText: "the live run's inbox is full"}
	}
	l.queue = append(l.queue, message)
	if l.posts != nil {
		l.delivered = append(l.delivered, message)
	}
	l.mu.Unlock()
	// The encoder hears of it now, unless it is busy (perhaps delivering this very message),
	// in which case it hears before its next call.
	if l.posts != nil && l.encMu.TryLock() {
		l.tellDelivered()
		l.encMu.Unlock()
	}
	l.wakeAll()
	return nil
}

// AttachSurface hands surface, width by height physical pixels, to the encoder for canvas
// key. It reports false when the run's encoder has no surfaces.
func (l *LiveRun) AttachSurface(key string, surface *gpu.GpuSurface, width, height uint32) bool {
	if l.surfaces == nil {
		return false
	}
	l.surfaces.Attach(key, surface, width, height)
	return true
}

// DetachSurface removes the surface of canvas key. It reports false when the run's encoder
// has no surfaces.
func (l *LiveRun) DetachSurface(key string) bool {
	if l.surfaces == nil {
		return false
	}
	l.surfaces.Detach(key)
	return true
}

// GpuStats returns the run's GPU work so far, when its encoder's surfaces count it.
func (l *LiveRun) GpuStats() (gpu.GpuStats, bool) {
	if s, ok := l.surfaces.(interface{ Stats() gpu.GpuStats }); ok {
		return s.Stats(), true
	}
	return gpu.GpuStats{}, false
}

// GpuPosted returns the GPU batches the program posted, as its encoder recorded them.
func (l *LiveRun) GpuPosted() []string {
	enc := l.lockEncoder()
	if enc == nil {
		return nil
	}
	defer l.encMu.Unlock()
	return enc.Recorded()
}

// GpuPixels returns the newest image of GPU canvas key: its width, height and RGBA8 pixels,
// when its encoder's surfaces keep them.
func (l *LiveRun) GpuPixels(key string) (uint32, uint32, []byte, bool) {
	if s, ok := l.surfaces.(interface {
		Pixels(key string) (uint32, uint32, []byte, bool)
	}); ok {
		return s.Pixels(key)
	}
	return 0, 0, nil, false
}

// Pause pauses the run in memory: sleep timers freeze with their remaining time, now()
// stops, and delivered messages and finished fetches are held. No-op when already paused or
// ended.
func (l *LiveRun) Pause() {
	l.mu.Lock()
	if l.ended || l.paused {
		l.mu.Unlock()
		return
	}
	now := time.Now()
	l.offsetMs += float64(now.Sub(l.base)) / float64(time.Millisecond)
	l.paused = true
	l.pausedAt = now
	l.pausedWall = wallMs()
	l.mu.Unlock()
	l.wakeAll()
}

// Restore ends a pause without telling the program (see Resume).
func (l *LiveRun) Restore() {
	if l.unpause() {
		l.wakeAll()
	}
}

// Resume continues a paused run; the program first receives {type: "resumed", pausedMs}.
// It fails with ErrorInvalidState once the run ended or when it isn't paused.
func (l *LiveRun) Resume() error {
	l.mu.Lock()
	if l.ended {
		l.mu.Unlock()
		return ended()
	}
	if !l.paused {
		l.mu.Unlock()
		return &IsoJSError{Kind: ErrorInvalidState, ReasonText: "the run isn't paused"}
	}
	pausedMs := float64(time.Since(l.pausedAt)) / float64(time.Millisecond)

	// Unpause and enqueue the resume greeting under the same lock so no older queued
	// message can be dequeued ahead of {type: "resumed", pausedMs}.
	l.paused = false
	l.base = time.Now()
	l.greetLocked(pausedMs)
	l.mu.Unlock()
	l.wakeAll()
	return nil
}

func (l *LiveRun) unpause() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.paused {
		return false
	}
	l.paused = false
	l.base = time.Now()
	return true
}

// snapshotState is what LiveRun.Snapshot keeps: the run's input (JSON), running time,
// when it paused (wall ms), its pending sleeps' deadlines in running time, and its encoder's
// Save.
type snapshotState struct {
	Format   string             `json:"format"`
	Version  int                `json:"version"`
	Input    string             `json:"input"`
	Clock    float64            `json:"clock"`
	PausedAt float64            `json:"pausedAt"`
	Sleeps   map[string]float64 `json:"sleeps"`
	Encoder  json.RawMessage    `json:"encoder,omitempty"`
}

// Snapshot saves a paused run's state as bytes for RestoreLiveRun; the run stays paused, and
// Resume continues it here. It fails with ErrorInvalidState unless paused, and with
// ErrorSnapshot while a fetch is in flight.
func (l *LiveRun) Snapshot() ([]byte, error) {
	l.mu.Lock()
	if l.ended {
		l.mu.Unlock()
		return nil, ended()
	}
	if !l.paused {
		l.mu.Unlock()
		return nil, &IsoJSError{Kind: ErrorInvalidState, ReasonText: "pause the run first"}
	}
	if l.fetching > 0 {
		l.mu.Unlock()
		return nil, snapshotError("a fetch is in flight: stop the run and start it again later")
	}
	state := snapshotState{
		Format:   snapshotFormat,
		Version:  snapshotVersion,
		Input:    l.inputJSON,
		Clock:    l.offsetMs,
		PausedAt: l.pausedWall,
		Sleeps:   make(map[string]float64, len(l.sleeps)),
	}

	// JSON has no Infinity: an infinite deadline is left out, and the restored sleep, finding no
	// saved deadline, takes now + Infinity again.
	for key, deadline := range l.sleeps {
		if !math.IsInf(deadline, 0) {
			state.Sleeps[key] = deadline
		}
	}
	l.mu.Unlock()
	if enc := l.lockEncoder(); enc != nil {
		saved := enc.Save()
		l.encMu.Unlock()
		state.Encoder = json.RawMessage(saved.ToJSONString())
	}
	bytes, err := json.Marshal(state)
	if err != nil {
		return nil, snapshotError(fmt.Sprintf("can't save the run: %v", err))
	}
	return bytes, nil
}

func decodeSnapshot(snapshot []byte) (*snapshotState, *IsoJSError) {
	var state snapshotState
	if err := json.Unmarshal(snapshot, &state); err != nil {
		return nil, snapshotError(fmt.Sprintf("the bytes aren't a live run's snapshot: %v", err))
	}
	if state.Format != snapshotFormat {
		return nil, snapshotError("the bytes aren't a live run's snapshot")
	}
	if state.Version != snapshotVersion {
		return nil, snapshotError(fmt.Sprintf("the snapshot's version %d isn't %d", state.Version, snapshotVersion))
	}
	return &state, nil
}

// Stop interrupts the live run and waits for its goroutine to finish: a waiting program wakes
// to an interrupted host call, and in-flight fetches are canceled.
func (l *LiveRun) Stop() {
	l.mu.Lock()
	if !l.ended {
		l.stopped = true
		if l.why == whyNone {
			l.why = whyStop
		}
	}
	l.mu.Unlock()
	l.interrupted.Store(true)
	l.cancel()
	l.wakeAll()
	<-l.done
}

// Wait blocks until the live run finishes.
func (l *LiveRun) Wait() {
	<-l.done
}

func ended() *IsoJSError {
	return &IsoJSError{Kind: ErrorInvalidState, ReasonText: "the run has ended"}
}

func snapshotError(reason string) *IsoJSError {
	return &IsoJSError{Kind: ErrorSnapshot, ReasonText: reason}
}

func sleepDuration(remainingMs float64) time.Duration {
	if remainingMs <= 0 || math.IsNaN(remainingMs) {
		return 0
	}
	ns := remainingMs * float64(time.Millisecond)
	if math.IsInf(ns, 1) || ns >= float64(maxSleepDuration) {
		return maxSleepDuration
	}
	return time.Duration(ns)
}

func wallMs() float64 {
	return float64(time.Now().UnixNano()) / float64(time.Millisecond)
}
