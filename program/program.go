package program

import (
	"context"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aperturerobotics/isojs/vm"
)

type runState int

const (
	stateRunning runState = iota
	stateAway
	stateFailed
	stateDone
)

// New constructs a Running execution starting at entry prototype 0.
func New(vm *VM, code string, typescript bool) *Running {
	return NewWithEntry(vm, code, 0, typescript)
}

// NewWithEntry constructs a Running execution whose body begins at entryProto.
func NewWithEntry(vm *VM, code string, entryProto int, typescript bool) *Running {
	return &Running{
		VM:             vm,
		Code:           code,
		EntryProto:     entryProto,
		TypeScript:     typescript,
		roundTripEvery: RoundTripTicks,
	}
}

// Program represents a compiled program ready to run once. Calling Close
// interrupts the run and cancels any host work in flight.
type Program struct {
	rt           *Runtime
	state        runState
	running      *Running
	failed       *Outcome
	shared       *Shared
	offload      bool
	worker       *offloadWorker
	moveAway     bool
	computedAway bool
	session      bool

	// wakeCh is a buffered 1-slot channel used to wake a parked driver loop.
	wakeCh chan struct{}
	timer  *time.Timer
	// roundTripOverride allows tests to enable or disable round-trip mode explicitly.
	roundTripOverride *bool
}

// NewProgram compiles code on rt and prepares a Program without running it.
func NewProgram(rt *Runtime, code Code, opts *ProgramOptions) *Program {
	return NewProgramWithEntry(rt, code, 0, opts)
}

// NewProgramWithEntry compiles code on rt starting at entryProto without running it.
func NewProgramWithEntry(rt *Runtime, code Code, entryProto int, opts *ProgramOptions) *Program {
	// Compile and initialize the VM or capture the compile-failure outcome.
	running, failed := rt.startProgram(code, entryProto, opts)
	if failed != nil {
		return newProgramWithState(rt, stateFailed, nil, failed)
	}
	return newProgramWithState(rt, stateRunning, running, nil)
}

func newProgramWithState(rt *Runtime, state runState, running *Running, failed *Outcome) *Program {
	// Wire the shared suspend watch into the VM host before returning the program.
	shared := NewShared()
	if state == stateRunning && running != nil {
		running.VM.Host.Shared = shared
	}
	return &Program{
		rt:      rt,
		state:   state,
		running: running,
		failed:  failed,
		shared:  shared,
		wakeCh:  make(chan struct{}, 1),
	}
}

// Resume creates a Program continuing a suspended run's Snapshot on rt.
func Resume(rt *Runtime, state *Snapshot) (*Program, error) {
	// Restore the snapshot and verify it belongs to a regular run, not a session.
	running, err := restore(rt, state)
	if err != nil {
		return nil, err
	}
	if running.VM.Session != nil {
		return nil, NewSnapshotError("This state is a session's: restore it with Runtime::restore_session.")
	}
	return newProgramWithState(rt, stateRunning, running, nil), nil
}

// NewSession creates a session Program whose top-level code runs on the first DriveSession.
func NewSession(rt *Runtime, code Code, opts *ProgramOptions) *Program {
	// Mark the program and its VM as session-scoped so the VM persists across calls.
	p := NewProgram(rt, code, opts)
	p.session = true
	if p.state == stateRunning && p.running != nil {
		p.running.VM.Session = &SessionState{}
	}
	return p
}

// NewLiveSession creates a single-thread live session Program with LiveRoots initialized.
func NewLiveSession(rt *Runtime, code Code, opts *ProgramOptions) *Program {
	// Initialize live roots before top-level execution so direct host calls can root values.
	p := NewSession(rt, code, opts)
	if p.state == stateRunning && p.running != nil {
		p.running.VM.Live = &LiveRoots{}
	}
	return p
}

// RestoreSession creates a session Program continuing from a saved session Snapshot.
func RestoreSession(rt *Runtime, state *Snapshot) (*Program, error) {
	// Restore the snapshot and verify it was saved from a session.
	running, err := restore(rt, state)
	if err != nil {
		return nil, err
	}
	if running.VM.Session == nil {
		return nil, NewSnapshotError("This state is a run's, not a session's: resume it with Runtime::resume.")
	}
	p := newProgramWithState(rt, stateRunning, running, nil)
	p.session = true
	return p, nil
}

// SessionVM returns the underlying VM for a session Program, or nil if compilation failed.
func (p *Program) SessionVM() *VM {
	if p.state == stateRunning && p.running != nil {
		return p.running.VM
	}
	return nil
}

// CompileStackBytes returns the native stack budget configured on this program's runtime.
func (p *Program) CompileStackBytes() int {
	return p.rt.Setup().CompileStackBytes
}

// Suspender returns a handle that can suspend this program from another goroutine.
func (p *Program) Suspender() Suspender {
	p.shared.watched.Store(true)
	return Suspender{shared: p.shared}
}

// Run executes the program to completion on the calling goroutine.
// If the program is suspended through a Suspender, Run reports a failure Outcome;
// use RunResumable to receive the suspended state instead.
func (p *Program) Run() (Outcome, error) {
	res, err := p.RunResumable()
	if err != nil {
		return Outcome{}, err
	}
	return doneOrSuspended(res), nil
}

// RunAsync executes the program asynchronously until completion or context cancellation.
// Long stretches of compute offload to a background worker goroutine when enabled.
func (p *Program) RunAsync(ctx context.Context) (Outcome, error) {
	res, err := p.RunResumableAsync(ctx)
	if err != nil {
		return Outcome{}, err
	}
	return doneOrSuspended(res), nil
}

// RunResumable executes the program on the calling goroutine until it finishes,
// is interrupted, or is suspended through a Suspender.
func (p *Program) RunResumable() (RunOutcome, error) {
	return p.driveLoop(context.Background())
}

// RunResumableAsync executes the program asynchronously with optional worker
// offloading until it finishes, is interrupted, is suspended, or ctx is canceled.
func (p *Program) RunResumableAsync(ctx context.Context) (RunOutcome, error) {
	p.offload = p.rt.Setup().Offload
	return p.driveLoop(ctx)
}

// DriveSession drives a session's VM through its top level or a host-configured
// call with fresh per-call time and step budgets, keeping the VM alive afterward.
func (p *Program) DriveSession(start func(*VM)) Outcome {
	// Short-circuit failed compilations and verify the session is still running.
	if p.state == stateFailed && p.failed != nil {
		return *p.failed
	}
	if p.state != stateRunning || p.running == nil {
		panic("a session's run stays in running state")
	}

	// Reset per-call timing and step budgets before invoking the call starter.
	r := p.running
	r.resetForSessionCall()
	if r.VM.Fatal == nil && start != nil {
		start(r.VM)
	}

	// Drive the session call to completion and collect idle garbage if healthy.
	res, err := p.driveLoop(context.Background())
	r.markResumed()
	var outcome Outcome
	if err == nil && res.IsDone() && res.Outcome != nil {
		outcome = *res.Outcome
	} else {
		outcome = vmOutcome(r.VM, r.Code)
	}
	if r.VM.Fatal == nil {
		r.VM.GCIdle()
	}
	return outcome
}

// DriveSessionGuarded runs DriveSession and converts any panic into a fatal
// ExecutionFailure Outcome so the session cannot continue in a torn state.
func (p *Program) DriveSessionGuarded(start func(*VM)) (out Outcome) {
	const panicMessage = "The host panicked during a session call."
	// Recover any panic from host or VM code and mark the session fatally failed.
	defer func() {
		// Ignore normal returns and record a fatal diagnostic on panic.
		if recover() == nil {
			return
		}
		var metadata any
		if vm := p.SessionVM(); vm != nil {
			if vm.Fatal == nil {
				vm.Fatal = &Diagnostic{
					Kind:    DiagnosticExecutionFailure,
					Message: panicMessage,
				}
			}
			metadata = vm.Host.Metadata()
		}
		out = Outcome{
			Err: &Diagnostic{
				Kind:    DiagnosticExecutionFailure,
				Message: panicMessage,
			},
			Metadata: metadata,
		}
	}()
	return p.DriveSession(start)
}

// SaveSession captures the session's state between calls so RestoreSession can continue it.
func (p *Program) SaveSession() (Snapshot, error) {
	// Refuse to save sessions that failed to compile or hit a fatal error.
	if p.state != stateRunning || p.running == nil {
		return Snapshot{}, newOtherSuspendError("The session failed to compile, so it can't be saved.")
	}
	r := p.running
	if r.VM.Fatal != nil {
		return Snapshot{}, newOtherSuspendError("The session failed, so it can't be saved: " + r.VM.Fatal.Message)
	}

	// Verify there are no live suspend blockers before capturing the snapshot.
	if err := checkSuspendBlockers(r.VM); err != nil {
		return Snapshot{}, err
	}
	snap, refusal := p.rt.captureSnapshot(r.VM, CaptureParams{
		Code:       r.Code,
		TypeScript: r.TypeScript,
	})
	if refusal != nil {
		return Snapshot{}, refused(r.VM, *refusal)
	}
	return snap, nil
}

// Close interrupts the program, abandons any pending cooperative block,
// reclaims any background offload worker, and cancels pending timers.
func (p *Program) Close() {
	// Stop all armed timeout timers first so no stale wakeups fire afterward.
	p.stopTimers()
	if p.state == stateRunning && p.running != nil {
		abandonPendingBlock(p.running.VM)
		p.running.VM.Host.Tasks.Clear()
	}
	if p.worker != nil {
		if p.state == stateAway {
			p.shared.requested.Store(true)
			reclaimed := p.worker.reclaim()
			if reclaimed != nil {
				abandonPendingBlock(reclaimed.VM)
				reclaimed.VM.Host.Tasks.Clear()
			}
		} else {
			p.worker.close()
		}
		p.worker = nil
	}
	if p.state != stateDone {
		p.state = stateDone
		p.running = nil
	}
}

func (p *Program) signalWake() {
	select {
	case p.wakeCh <- struct{}{}:
	default:
	}
}

func (p *Program) stopTimers() {
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
}

func (p *Program) driveLoop(ctx context.Context) (RunOutcome, error) {
	// Stop armed timers whenever the drive loop exits.
	defer p.stopTimers()

	for {
		done, outcome, err := p.advance(ctx)
		if done {
			return outcome, err
		}
		if err := p.waitNext(ctx); err != nil {
			p.Close()
			p.shared.finish(DoneOutcome(failedInterrupted()))
			return RunOutcome{}, ErrInterrupted
		}
	}
}

func (p *Program) waitNext(ctx context.Context) error {
	// Wait either for an offloaded worker stretch, a wake signal, or cancellation.
	if p.state == stateAway && p.worker != nil {
		select {
		case r := <-p.worker.doneChan():
			p.running = r
			p.state = stateRunning
			p.computedAway = true
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	select {
	case <-p.wakeCh:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *Program) advance(ctx context.Context) (bool, RunOutcome, error) {
	// Bracket each step with CPU meter enter/leave when thread CPU accounting is active.
	if p.state == stateRunning && p.running != nil && p.running.VM.CPU != nil {
		p.running.VM.CPU.Enter()
	}
	done, outcome, err := p.step(ctx)
	if p.state == stateRunning && p.running != nil && p.running.VM.CPU != nil {
		p.running.VM.CPU.Leave(!done)
	}
	return done, outcome, err
}

func (p *Program) step(ctx context.Context) (bool, RunOutcome, error) {
	// Handle compile-time failures immediately without entering the execution loop.
	if p.state == stateFailed && p.failed != nil {
		outcome := DoneOutcome(*p.failed)
		p.state = stateDone
		p.failed = nil
		p.shared.finish(outcome)
		return true, outcome, nil
	}

	for {
		if ctx.Err() != nil {
			p.Close()
			p.shared.finish(DoneOutcome(failedInterrupted()))
			return true, RunOutcome{}, ErrInterrupted
		}
		if p.state == stateAway {
			return false, RunOutcome{}, nil
		}
		if p.state != stateRunning || p.running == nil {
			return false, RunOutcome{}, nil
		}

		r := p.running
		computed := p.computedAway
		p.computedAway = false
		if !computed {
			if p.prepareStep(r) {
				break
			}
			if p.drainReadyTasks(r) {
				break
			}
			if p.runOrOffload(r) {
				continue
			}
		}
		if handled, pending := p.pollPendingBlock(r); handled {
			if pending {
				return false, RunOutcome{}, nil
			}
			continue
		}
		if p.launchQueuedCalls(r) {
			continue
		}
		if r.VM.Outcome != nil || r.VM.Fatal != nil {
			break
		}
		if p.handleOffloadStop(r) {
			continue
		}
		if r.VM.Suspended {
			if suspended := p.checkpoint(); suspended != nil {
				return true, *suspended, nil
			}
			continue
		}
		if r.VM.Host.Tasks.HasReady() {
			continue
		}
		if suspended := p.maybeRoundTripAtHostStop(r); suspended != nil {
			return true, *suspended, nil
		}
		// A round trip may have swapped in a freshly restored VM; park on that one.
		r = p.running
		if r.VM.Fatal != nil {
			break
		}
		if p.parkForWake(r) {
			continue
		}
		return false, RunOutcome{}, nil
	}

	return p.finishRun()
}

func (p *Program) prepareStep(r *Running) (stop bool) {
	// Account for cooperative block wait time under wall-clock slicing and check time limits.
	r.VM.StackBudget = DefaultRunStackBudget
	if r.VM.PendingBlock != nil && r.VM.CPU == nil {
		elapsed := time.Since(r.VM.PendingBlock.WallSince)
		r.VM.PendingBlock.WallSince = time.Now()
		if r.VM.Slice != nil && r.VM.Slice.Wall != nil {
			*r.VM.Slice.Wall += elapsed
		}
	}
	if r.VM.CheckTime() != nil {
		abandonPendingBlock(r.VM)
		return true
	}

	// Arm offload deadline when not waiting on a cooperative block.
	waitingBlock := r.VM.PendingBlock != nil && !r.VM.PendingBlock.HasResult
	if p.offload && !waitingBlock {
		deadline := time.Now().Add(OffloadAfter)
		r.VM.Host.EnsureOffload().At = &deadline
	}

	// Initialize clocks, budgets, restarted calls, and main entry on the first step.
	if !r.started {
		r.started = true
		r.VM.Start = time.Now().Add(-r.ActiveBefore)
		if r.VM.CPU != nil {
			r.VM.CPU.Start(r.ActiveBefore, r.Carried)
			r.VM.CPU.Enter()
		}
		r.VM.SliceStart(r.Carried)
		if p.roundTripsEnabled(r.VM) {
			r.VM.StartRoundTrip(r.roundTripEvery)
		}
		if r.VM.RestartCallsFn != nil {
			r.VM.RestartCallsFn(r.VM)
		}
		if r.VM.Frames == 0 && !r.resumed() {
			r.VM.CooperativeBlock = true
			if r.VM.CallMainFn != nil {
				r.VM.CallMainFn(r.VM, r.EntryProto)
			}
			r.VM.CooperativeBlock = false
		}
	}
	return false
}

func (p *Program) drainReadyTasks(r *Running) (stop bool) {
	// Deliver settled async host tasks to the VM inbox and check for interruptions.
	ready := r.VM.Host.Tasks.PollReady()
	for _, item := range ready {
		r.VM.Host.Settled(item.PromiseID)
		if item.Settlement.Kind == SettlementInterrupted {
			r.VM.Host.Interrupted = true
			r.VM.Fatal = &Diagnostic{
				Kind:    DiagnosticExecutionFailure,
				Message: "The run was interrupted by a host call.",
			}
		}
		r.VM.Inbox = append(r.VM.Inbox, item)
	}
	if r.VM.Fatal != nil {
		abandonPendingBlock(r.VM)
		return true
	}
	return false
}

func (p *Program) runOrOffload(r *Running) (movedAway bool) {
	// Skip compute while a cooperative block is still unresolved.
	if r.VM.PendingBlock != nil && !r.VM.PendingBlock.HasResult {
		return false
	}

	// Move the compute stretch to the background worker if previously requested.
	away := p.moveAway
	p.moveAway = false
	if away && p.worker != nil {
		r.VM.Host.EnsureOffload().At = nil
		if r.VM.CPU != nil {
			r.VM.CPU.Leave(false)
		}
		p.state = stateAway
		p.running = nil
		p.worker.compute(r)
		return true
	}

	// Run frames and microtasks on this goroutine, then perform safe-point GC and heap checks.
	r.VM.CooperativeBlock = true
	r.VM.ContinueFrames()
	if !r.VM.Suspended && r.VM.PendingBlock == nil {
		r.VM.Drive()
	}
	r.VM.CooperativeBlock = false

	// Run garbage collection and heap metering at a safe point when no block is
	// pending.
	if r.VM.PendingBlock == nil {
		if r.VM.GCPending && r.VM.Fatal == nil {
			r.VM.GCPoint()
		}
		if r.VM.Fatal == nil && r.VM.Outcome == nil && !r.VM.Suspended {
			r.VM.GCIdle()
		}
		if r.VM.HeapMeterEnabled && r.VM.Fatal == nil && r.VM.Outcome == nil {
			r.VM.HeapPoint(0)
			if !r.VM.Suspended {
				r.VM.HeapWait()
			}
		}
	}
	if r.VM.Host.Offload != nil {
		r.VM.Host.Offload.At = nil
	}
	return false
}

func (p *Program) pollPendingBlock(r *Running) (handled bool, pending bool) {
	// Poll a cooperative synchronous block without running microtasks or checkpointing.
	pb := r.VM.PendingBlock
	if pb == nil {
		return false, false
	}
	r.VM.Host.Tasks.SetParent(p.signalWake)
	if pb.Poll == nil {
		return true, true
	}

	// Store the result immediately when ready, otherwise arm timeout and park.
	ready, res, err := pb.Poll()
	if ready {
		r.VM.Suspended = false
		pb.HasResult = true
		pb.Result = res
		pb.Err = err
		return true, false
	}
	pb.WallSince = time.Now()
	p.armTimeout(r)
	return true, !r.VM.Host.Tasks.HasReady()
}

func (p *Program) launchQueuedCalls(r *Running) (shouldContinue bool) {
	// Launch queued host calls unless the VM stopped due to exceeding its memory limit.
	overMemory := r.VM.Fatal != nil && r.VM.Fatal.Kind == DiagnosticMemoryLimitExceeded
	if len(r.VM.Host.Queued) == 0 || overMemory {
		return false
	}
	launchHostCalls(r.VM)
	return r.VM.Outcome == nil && r.VM.Fatal == nil && !r.VM.Suspended
}

func (p *Program) handleOffloadStop(r *Running) bool {
	// Transition to background offload when the compute slice exceeded OffloadAfter,
	// unless a suspend request is pending (suspend takes priority). Due is consumed
	// either way so a refused suspend cannot leave it stale for a later stop.
	if !r.VM.Suspended || r.VM.Host.Offload == nil || !r.VM.Host.Offload.Due {
		return false
	}
	r.VM.Host.Offload.Due = false
	if p.shared.Requested() {
		return false
	}

	// Clear the stop flags and lazily spawn the offload worker.
	r.VM.Suspended = false
	r.VM.SuspendWanted = false
	if p.worker == nil {
		p.worker = spawnOffloadWorker()
	}
	p.moveAway = p.worker != nil
	p.offload = p.moveAway
	return true
}

func (p *Program) maybeRoundTripAtHostStop(r *Running) *RunOutcome {
	// In round-trip test mode, serialize and restore at every host stop before parking.
	if !p.roundTripsEnabled(r.VM) || len(r.VM.Host.Calls) == 0 {
		return nil
	}
	r.VM.SuspendWanted = true
	r.VM.Suspended = true
	if suspended := p.checkpoint(); suspended != nil {
		return suspended
	}
	if p.state == stateRunning && p.running != nil {
		p.running.VM.Suspended = false
		p.running.VM.SuspendWanted = false
	}
	return nil
}

func (p *Program) parkForWake(r *Running) (retryImmediately bool) {
	// Register wake callbacks and re-check for races before parking the driver.
	r.VM.Host.Tasks.SetParent(p.signalWake)
	p.shared.setWaker(p.signalWake)
	if p.shared.Requested() {
		return true
	}
	p.armTimeout(r)
	return r.VM.Host.Tasks.HasReady()
}

func (p *Program) finishRun() (bool, RunOutcome, error) {
	// Sessions stay in stateRunning for subsequent calls; regular runs transition to stateDone.
	if p.session {
		return true, DoneOutcome(vmOutcome(p.running.VM, p.running.Code)), nil
	}

	// Detach the finished run and close its worker.
	r := p.running
	p.state = stateDone
	p.running = nil
	if p.worker != nil {
		p.worker.close()
		p.worker = nil
	}

	// Report an interrupted run as a failure.
	if r.VM.Host.Interrupted {
		p.shared.finish(DoneOutcome(failedInterrupted()))
		return true, RunOutcome{}, ErrInterrupted
	}

	// Finish the run normally and publish its outcome.
	outcome := DoneOutcome(finishRunning(r))
	p.shared.finish(outcome)
	return true, outcome, nil
}

func (p *Program) checkpoint() *RunOutcome {
	// Handle a safe-point stop: either answer an explicit suspend request or perform a round trip.
	if p.state != stateRunning || p.running == nil {
		return nil
	}
	r := p.running
	r.VM.Suspended = false
	r.VM.SuspendWanted = false
	launchHostCalls(r.VM)

	// Skip the checkpoint when no suspend was requested and no round trip is due.
	hasRequest, maxBytes := p.shared.takeRequest()
	if !hasRequest && p.shouldSkipRoundTrip(r) {
		return nil
	}

	// Measure the run's budget and capture a snapshot of the VM.
	used, carried := r.VM.BudgetUsed()
	active := max(used, r.ActiveBefore)
	snap, refusal := p.rt.captureSnapshot(r.VM, CaptureParams{
		Code:       r.Code,
		TypeScript: r.TypeScript,
		Active:     active,
		Carried:    carried,
	})

	// Answer the suspend request, or perform a round trip.
	if hasRequest {
		return p.answerSuspendRequest(r, snap, refusal, maxBytes)
	}
	p.performRoundTrip(r, snap, refusal, used)
	return nil
}

func (p *Program) shouldSkipRoundTrip(r *Running) bool {
	// Skip round-trip checkpoints while skip debt remains or un-restorable calls are active.
	if r.skip > 0 {
		r.skip--
		return true
	}
	hasUnnamedCall := false
	for _, call := range r.VM.Host.Calls {
		if call.Path == "" {
			hasUnnamedCall = true
			break
		}
	}
	if hasUnnamedCall || r.VM.Host.HasRoundTripBlocker() {
		r.roundTripEvery = min(r.roundTripEvery*2, RoundTripMax)
		return true
	}
	return false
}

func (p *Program) answerSuspendRequest(r *Running, snap Snapshot, refusal *Refusal, maxBytes *int) *RunOutcome {
	// Validate snapshot capture, live blockers, and byte limits before suspending.
	if refusal != nil {
		p.shared.answer(RunOutcome{}, refused(r.VM, *refusal))
		return nil
	}
	if err := checkSuspendBlockers(r.VM); err != nil {
		p.shared.answer(RunOutcome{}, err)
		return nil
	}
	size := len(p.rt.snapshotToBytes(&snap))
	if maxBytes != nil && size > *maxBytes {
		err := newOtherSuspendError(
			"The run's state takes " + strconv.Itoa(size) + " bytes, more than the " + strconv.Itoa(*maxBytes) + "-byte limit, so it couldn't be suspended.",
		)
		p.shared.answer(RunOutcome{}, err)
		return nil
	}

	// Detach active host calls, notify all waiters, and transition the run to stateDone.
	outcome := SuspendedOutcome(Suspended{State: snap})
	p.detach()
	p.state = stateDone
	p.running = nil
	if p.worker != nil {
		p.worker.close()
		p.worker = nil
	}
	p.shared.answer(outcome, nil)
	p.shared.finish(outcome)
	return &outcome
}

func (p *Program) performRoundTrip(r *Running, snap Snapshot, refusal *Refusal, used time.Duration) {
	// Serialize and restore into a fresh VM to prove state is plain data.
	if refusal != nil {
		return
	}
	bytes := p.rt.snapshotToBytes(&snap)
	saved := max(r.VM.HeapLen-r.VM.SnapshotBaseHeap, 0)
	skip := uint32(saved/roundTripHeapDivisor + len(bytes)/roundTripBytesDivisor)

	// Decode the snapshot and restore a fresh run, failing the VM on error.
	decoded, err := p.rt.snapshotFromBytes(bytes, snap.Header)
	if err != nil {
		return
	}
	fresh, err := restore(p.rt, &decoded)
	if err != nil {
		r.VM.Fatal = &Diagnostic{
			Kind:    DiagnosticExecutionFailure,
			Message: "Round trip failed: " + err.Error(),
		}
		return
	}

	// Swap the restored VM into place while preserving original clock start and backoff.
	fresh.VM.Host.Shared = p.shared
	fresh.ActiveBefore = used
	fresh.roundTripEvery = min(r.roundTripEvery*2, RoundTripMax)
	fresh.skip = skip
	p.detach()
	p.running = fresh
}

func (p *Program) detach() {
	// Mark the run as suspending and detach all in-flight host calls before dropping state.
	if p.state != stateRunning || p.running == nil {
		return
	}
	r := p.running
	r.VM.Host.Suspending.Store(true)
	for _, call := range r.VM.Host.Calls {
		call.Detached.Store(true)
	}
	r.VM.Host.Calls = nil
	r.VM.Host.Tasks.Clear()
}

func (p *Program) armTimeout(r *Running) {
	// Schedule a timer wakeup for the VM's timeout_ms while waiting on host work.
	if r.VM.Limits.TimeoutMS == nil {
		return
	}
	limit := time.Duration(*r.VM.Limits.TimeoutMS) * time.Millisecond
	if r.VM.CPU == nil {
		if r.timerArmed {
			return
		}
		r.timerArmed = true
		start := r.VM.Start
		if start.IsZero() {
			start = time.Now().Add(-r.ActiveBefore)
		}
		delay := max(time.Until(start.Add(limit)), 0)
		p.scheduleWake(delay)
		return
	}

	// Arm the CPU wake timer when it is not already set in the future.
	now := time.Now()
	if r.VM.CPU.Armed == nil || !r.VM.CPU.Armed.After(now) {
		waitLeft := r.VM.CPU.RemainingWait(limit)
		at := now.Add(waitLeft)
		r.VM.CPU.Armed = &at
		p.scheduleWake(waitLeft)
	}
}

func (p *Program) scheduleWake(delay time.Duration) {
	// Keep at most one armed timer so repeated parks cannot accumulate timers.
	if p.timer != nil {
		p.timer.Stop()
	}
	p.timer = time.AfterFunc(delay, p.signalWake)
}

func (p *Program) roundTripsEnabled(vm *VM) bool {
	if p.shared.Watched() || vm.Live != nil {
		return false
	}
	if p.roundTripOverride != nil {
		return *p.roundTripOverride
	}
	return roundTripEnvEnabled()
}

// roundTripEnvEnabled reports whether ISOJS_ROUNDTRIP=1, read once.
var roundTripEnvEnabled = sync.OnceValue(func() bool { return os.Getenv("ISOJS_ROUNDTRIP") == "1" })

func restore(rt *Runtime, state *Snapshot) (*Running, error) {
	// Rebuild a fresh Running instance from the snapshot header and restore VM state.
	if state == nil {
		return nil, NewSnapshotError("snapshot is nil")
	}

	// Build the running instance from the runtime's resume hook or from the
	// header.
	var (
		running *Running
		err     error
	)
	if rt != nil && rt.StartForResumeFn != nil {
		running, err = rt.StartForResumeFn(rt, state.Header)
		if err != nil {
			return nil, err
		}
	} else if rt == nil || rt.StartFn == nil {
		vm := newEngineVMForRestore(state.Header)
		running = New(vm, state.Header.Code, state.Header.TypeScript)
	} else {
		vm := &VM{}
		if state.Header.IsSession {
			vm.Session = &SessionState{}
		}
		running = New(vm, state.Header.Code, state.Header.TypeScript)
	}

	// Restore the VM state through the runtime hook or the real engine.Session.
	if rt != nil && rt.RestoreFn != nil {
		if err := rt.RestoreFn(running.VM, state); err != nil {
			return nil, err
		}
	} else if running.VM.EngineSession != nil && vm.IsSnapshot(state.Data) {
		if err := running.VM.EngineSession.RestoreSnapshot(state.Data); err != nil {
			return nil, NewSnapshotError(err.Error())
		}
	}

	// Rebudget the VM and carry the run's accounting over from the header.
	running.VM.Rebudget()
	running.ActiveBefore = state.Header.Active
	running.Carried = state.Header.Carried
	running.markResumed()
	return running, nil
}

func checkSuspendBlockers(vm *VM) error {
	// Refuse suspension when live response bodies or active resource guards are reachable.
	if vm.Host.SuspendBlockersFn == nil {
		return nil
	}
	blockers := vm.Host.SuspendBlockersFn(vm)
	if len(blockers.Responses) > 0 {
		return newOtherSuspendError(
			"The run can't be suspended while it holds a response from " + strings.Join(blockers.Responses, ", ") + " whose body is still live.",
		)
	}
	if len(blockers.Guards) > 0 {
		return newOtherSuspendError(
			"The run can't be suspended while it holds an active resource: " + strings.Join(blockers.Guards, ", ") + ".",
		)
	}
	return nil
}

func refused(vm *VM, refusal Refusal) *SuspendError {
	// Translate a snapshot Refusal into a structured SuspendError.
	if refusal.Kind == RefusalRunning {
		calls := make([]RunningCall, len(refusal.Calls))
		for i, c := range refusal.Calls {
			calls[i] = RunningCall{
				Key:  vm.Host.Key(c.CallID),
				Path: c.Path,
			}
		}
		return newRunningSuspendError(calls)
	}
	return newOtherSuspendError("The run's state couldn't be saved: " + refusal.Message)
}

func launchHostCalls(vm *VM) {
	// Drain and invoke all queued host call launchers in FIFO order.
	queued := vm.Host.Queued
	vm.Host.Queued = nil
	for _, fn := range queued {
		if fn != nil {
			fn(vm)
		}
	}
}

func abandonPendingBlock(vm *VM) {
	if vm.PendingBlock != nil {
		vm.PendingBlock = nil
		vm.Host.AbandonedBlocks++
	}
}

func finishRunning(r *Running) Outcome {
	if r.VM.FinishFn != nil {
		return r.VM.FinishFn(r.VM, r.Code)
	}
	return vmOutcome(r.VM, r.Code)
}

func vmOutcome(vm *VM, code string) Outcome {
	// Produce the final Outcome from explicit VM outcome, fatal diagnostic, or default.
	if vm.OutcomeFn != nil {
		return vm.OutcomeFn(vm, code)
	}
	if vm.Fatal != nil {
		fatal := *vm.Fatal
		return Outcome{
			Err:      &fatal,
			Metadata: vm.Host.Metadata(),
		}
	}
	if vm.Outcome != nil {
		return *vm.Outcome
	}
	return Outcome{Metadata: vm.Host.Metadata()}
}

func doneOrSuspended(res RunOutcome) Outcome {
	if res.IsDone() && res.Outcome != nil {
		return *res.Outcome
	}
	return failedSuspended()
}

func failedSuspended() Outcome {
	return Outcome{
		Err: &Diagnostic{
			Kind:    DiagnosticExecutionFailure,
			Message: "The run was suspended; use run_resumable to receive its state.",
		},
	}
}

func failedInterrupted() Outcome {
	return Outcome{
		Err: &Diagnostic{
			Kind:    DiagnosticExecutionFailure,
			Message: "The run was interrupted.",
		},
	}
}
