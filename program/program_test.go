package program

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

//go:fix inline
func intPtr(v int) *int {
	return new(v)
}

//go:fix inline
func u64Ptr(v uint64) *uint64 {
	return new(v)
}

//go:fix inline
func boolPtr(v bool) *bool {
	return new(v)
}

func TestRunAndEntryProto(t *testing.T) {
	// Verify NewProgramWithEntry passes entryProto to CallMainFn and completes via Run.
	var seenEntry int
	rt := NewRuntime(RuntimeSetup{CompileStackBytes: 4096})
	rt.StartFn = func(_ *Runtime, code Code, entryProto int, _ *ProgramOptions) (*Running, *Outcome) {
		vm := &VM{
			CallMainFn: func(v *VM, entry int) {
				seenEntry = entry
				v.Outcome = &Outcome{Value: "ok:" + code.Source}
			},
		}
		return NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
	}

	p := NewProgramWithEntry(rt, Code{Source: "main()", TypeScript: true}, 7, nil)
	if got := p.CompileStackBytes(); got != 4096 {
		t.Fatalf("CompileStackBytes() = %d, want 4096", got)
	}
	outcome, err := p.Run()
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if seenEntry != 7 {
		t.Fatalf("seenEntry = %d, want 7", seenEntry)
	}
	if outcome.Value != "ok:main()" {
		t.Fatalf("outcome.Value = %v, want ok:main()", outcome.Value)
	}
}

func TestCompileFailureFinishesAndUnblocksSuspender(t *testing.T) {
	// Compile failures should immediately return the failure outcome and resolve suspenders.
	rt := NewRuntime(RuntimeSetup{})
	rt.StartFn = func(_ *Runtime, _ Code, _ int, _ *ProgramOptions) (*Running, *Outcome) {
		return nil, &Outcome{
			Err: &Diagnostic{Kind: DiagnosticCompileError, Message: "syntax error"},
		}
	}

	p := NewProgram(rt, Code{Source: "bad("}, nil)
	susp := p.Suspender()
	res, err := p.RunResumable()
	if err != nil {
		t.Fatalf("RunResumable() error = %v", err)
	}
	if !res.IsDone() || res.Outcome == nil || res.Outcome.Err == nil || res.Outcome.Err.Message != "syntax error" {
		t.Fatalf("unexpected RunOutcome: %+v", res)
	}

	// A Suspender called after completion must return the same finished outcome.
	suspRes, suspErr := susp.Suspend(nil)
	if suspErr != nil {
		t.Fatalf("Suspend() error = %v", suspErr)
	}
	if !suspRes.IsDone() || suspRes.Outcome.Err.Message != "syntax error" {
		t.Fatalf("unexpected Suspend RunOutcome: %+v", suspRes)
	}
}

func TestSuspendAndResumeLifecycle(t *testing.T) {
	// Verify suspending a running program detaches calls, returns the same snapshot
	// to both caller and suspender, and resumes cleanly to completion.
	startedCh := make(chan struct{})
	call := &HostCall{ID: 42, Path: "fetch"}
	var resumedSteps atomic.Int32

	rt := NewRuntime(RuntimeSetup{})
	rt.StartFn = func(_ *Runtime, code Code, entryProto int, _ *ProgramOptions) (*Running, *Outcome) {
		// Configure a VM with an active host call that yields when suspension is requested.
		vm := &VM{}
		vm.Host.Calls = []*HostCall{call}
		vm.CallMainFn = func(v *VM, _ int) {
			close(startedCh)
		}
		vm.ContinueFramesFn = func(v *VM) {
			if v.Host.Shared != nil && v.Host.Shared.Requested() {
				v.Suspended = true
			}
		}
		return NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
	}
	rt.StartForResumeFn = func(_ *Runtime, header SnapshotHeader) (*Running, error) {
		vm := &VM{
			ContinueFramesFn: func(v *VM) {
				resumedSteps.Add(1)
				v.Outcome = &Outcome{Value: "resumed:" + header.Code}
			},
		}
		return New(vm, header.Code, header.TypeScript), nil
	}

	p := NewProgram(rt, Code{Source: "work()"}, nil)
	susp := p.Suspender()

	type runResult struct {
		res RunOutcome
		err error
	}
	runCh := make(chan runResult, 1)
	go func() {
		res, err := p.RunResumable()
		runCh <- runResult{res: res, err: err}
	}()

	<-startedCh
	suspOutcome, suspErr := susp.Suspend(nil)
	if suspErr != nil {
		t.Fatalf("Suspend() error = %v", suspErr)
	}
	runRes := <-runCh
	if runRes.err != nil {
		t.Fatalf("RunResumable() error = %v", runRes.err)
	}
	if !suspOutcome.IsSuspended() || !runRes.res.IsSuspended() {
		t.Fatalf("expected suspended outcomes, got susp=%+v run=%+v", suspOutcome, runRes.res)
	}
	if !call.Detached.Load() {
		t.Fatal("expected active host call to be detached on suspend")
	}

	// Resume from the captured snapshot and verify completion.
	resumed, err := Resume(rt, &suspOutcome.Suspended.State)
	if err != nil {
		t.Fatalf("Resume() error = %v", err)
	}
	finalOutcome, err := resumed.Run()
	if err != nil {
		t.Fatalf("resumed Run() error = %v", err)
	}
	if finalOutcome.Value != "resumed:work()" || resumedSteps.Load() != 1 {
		t.Fatalf("unexpected resumed outcome=%+v steps=%d", finalOutcome, resumedSteps.Load())
	}
}

func TestRunReportsFailureWhenSuspended(t *testing.T) {
	// Program.Run should convert a suspension into an ExecutionFailure Outcome.
	startedCh := make(chan struct{})
	rt := NewRuntime(RuntimeSetup{})
	rt.StartFn = func(_ *Runtime, code Code, entryProto int, _ *ProgramOptions) (*Running, *Outcome) {
		vm := &VM{
			CallMainFn: func(_ *VM, _ int) {
				close(startedCh)
			},
			ContinueFramesFn: func(v *VM) {
				if v.Host.Shared != nil && v.Host.Shared.Requested() {
					v.Suspended = true
				}
			},
		}
		return NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
	}

	p := NewProgram(rt, Code{Source: "run()"}, nil)
	susp := p.Suspender()
	doneCh := make(chan Outcome, 1)
	go func() {
		out, err := p.Run()
		if err != nil {
			t.Errorf("Run() unexpected error: %v", err)
		}
		doneCh <- out
	}()

	<-startedCh
	suspRes, err := susp.Suspend(nil)
	if err != nil || !suspRes.IsSuspended() {
		t.Fatalf("Suspend() = %+v, %v; want suspended", suspRes, err)
	}
	out := <-doneCh
	if out.Err == nil || out.Err.Kind != DiagnosticExecutionFailure {
		t.Fatalf("Run() outcome = %+v, want ExecutionFailure", out)
	}
}

func TestSuspendRefusalsAndMaxBytes(t *testing.T) {
	// Verify sync call refusal, live response/guard blockers, snapshot refusals,
	// and maxBytes refusal all leave the run alive to complete.
	t.Run("sync_call_refusal", func(t *testing.T) {
		// Verify EnterSync causes an immediate SuspendError with singular grammar.
		shared := NewShared()
		shared.watched.Store(true)
		shared.EnterSync("r1:1", "fs.readFile")
		susp := Suspender{shared: shared}

		// Assert the formatted message and RunningCall key.
		_, err := susp.Suspend(nil)
		var se *SuspendError
		if !errors.As(err, &se) {
			t.Fatalf("expected *SuspendError, got %v", err)
		}
		want := "The run can't be suspended while fs.readFile is running."
		if se.Error() != want || len(se.Running) != 1 || se.Running[0].Key != "r1:1" {
			t.Fatalf("unexpected SuspendError: %+v", se)
		}
		shared.LeaveSync()
	})

	t.Run("enter_sync_wakes_waiting_suspender", func(t *testing.T) {
		// Verify EnterSync wakes a goroutine already blocked inside Suspend.
		shared := NewShared()
		shared.watched.Store(true)
		susp := Suspender{shared: shared}

		errCh := make(chan error, 1)
		go func() {
			_, err := susp.Suspend(nil)
			errCh <- err
		}()

		for !shared.Requested() {
			time.Sleep(time.Millisecond)
		}
		shared.EnterSync("r2:9", "db.query")
		err := <-errCh
		var se *SuspendError
		if !errors.As(err, &se) || !strings.Contains(se.Message, "db.query is running.") {
			t.Fatalf("expected db.query SuspendError, got %v", err)
		}
	})

	t.Run("max_bytes_and_blockers_leave_run_untouched", func(t *testing.T) {
		stepCh := make(chan struct{})
		releaseCh := make(chan struct{})

		// phase selects which blocker SuspendBlockersFn reports; it is written by
		// the test goroutine and read by the run goroutine.
		var phase atomic.Int32
		rt := NewRuntime(RuntimeSetup{})
		rt.ToBytesFn = func(_ *Snapshot) []byte {
			return make([]byte, 128)
		}
		rt.StartFn = func(_ *Runtime, code Code, entryProto int, _ *ProgramOptions) (*Running, *Outcome) {
			vm := &VM{}
			vm.Host.SuspendBlockersFn = func(*VM) SuspendBlockers {
				switch phase.Load() {
				case 1:
					return SuspendBlockers{Responses: []string{"fetch"}}
				case 2:
					return SuspendBlockers{Guards: []string{"fileLock"}}
				}
				return SuspendBlockers{}
			}
			vm.CallMainFn = func(*VM, int) {
				phase.Store(1)
				close(stepCh)
			}
			vm.ContinueFramesFn = func(v *VM) {
				if v.Host.Shared != nil && v.Host.Shared.Requested() {
					v.Suspended = true
					return
				}
				select {
				case <-releaseCh:
					v.Outcome = &Outcome{Value: "completed"}
				default:
				}
			}
			return NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
		}

		p := NewProgram(rt, Code{Source: "blocked()"}, nil)
		susp := p.Suspender()
		doneCh := make(chan RunOutcome, 1)
		go func() {
			res, err := p.RunResumable()
			if err != nil {
				t.Errorf("RunResumable() error = %v", err)
			}
			doneCh <- res
		}()

		<-stepCh

		// First attempt fails because of a live response body.
		_, err := susp.Suspend(nil)
		if err == nil || !strings.Contains(err.Error(), "response from fetch whose body is still live") {
			t.Fatalf("expected response blocker error, got %v", err)
		}

		// Second attempt fails because of an active guard.
		phase.Store(2)
		_, err = susp.Suspend(nil)
		if err == nil || !strings.Contains(err.Error(), "active resource: fileLock") {
			t.Fatalf("expected guard blocker error, got %v", err)
		}

		// Third attempt fails because serialized state exceeds maxBytes.
		phase.Store(3)
		_, err = susp.Suspend(new(64))
		if err == nil || !strings.Contains(err.Error(), "takes 128 bytes, more than the 64-byte limit") {
			t.Fatalf("expected maxBytes error, got %v", err)
		}

		// Allow the run to complete normally after the failed suspend attempts.
		close(releaseCh)
		p.signalWake()
		res := <-doneCh
		if !res.IsDone() || res.Outcome.Value != "completed" {
			t.Fatalf("expected completed run after refusals, got %+v", res)
		}
	})

	t.Run("refusal_formatting", func(t *testing.T) {
		vm := &VM{}
		vm.Host.RunID = "run42"

		multi := refused(vm, Refusal{
			Kind: RefusalRunning,
			Calls: []RefusalCall{
				{CallID: 1, Path: "fetch"},
				{CallID: 2, Path: "api.list"},
			},
		})
		wantMulti := "The run can't be suspended while fetch, api.list are running."
		if multi.Message != wantMulti || len(multi.Running) != 2 || multi.Running[0].Key != "run42:1" {
			t.Fatalf("unexpected multi refusal: %+v", multi)
		}

		other := refused(vm, Refusal{Kind: RefusalOther, Message: "unserializable closure"})
		wantOther := "The run's state couldn't be saved: unserializable closure"
		if other.Message != wantOther {
			t.Fatalf("unexpected other refusal: %+v", other)
		}
	})
}

func TestAsyncTasksInterruptionAndContextCancel(t *testing.T) {
	// Verify settled async host tasks wake a parked run and SettlementInterrupted interrupts it.
	t.Run("task_settlement_wakes_run", func(t *testing.T) {
		var vmRef *VM
		readyCh := make(chan struct{})
		rt := NewRuntime(RuntimeSetup{})
		rt.StartFn = func(_ *Runtime, code Code, entryProto int, _ *ProgramOptions) (*Running, *Outcome) {
			vm := &VM{}
			vmRef = vm
			vm.CallMainFn = func(v *VM, _ int) {
				v.Host.Calls = append(v.Host.Calls, &HostCall{ID: 5, Path: "fetch"})
				close(readyCh)
			}
			vm.ContinueFramesFn = func(v *VM) {
				if len(v.Inbox) > 0 {
					v.Outcome = &Outcome{Value: v.Inbox[0].Settlement.Value}
				}
			}
			return NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
		}

		p := NewProgram(rt, Code{Source: "await fetch()"}, nil)
		go func() {
			<-readyCh
			vmRef.Host.Tasks.Enqueue(TaskResult{
				PromiseID:  5,
				Settlement: Settlement{Kind: SettlementResolved, Value: "payload"},
			})
		}()

		out, err := p.RunAsync(context.Background())
		if err != nil {
			t.Fatalf("RunAsync() error = %v", err)
		}
		if out.Value != "payload" {
			t.Fatalf("outcome.Value = %v, want payload", out.Value)
		}
	})

	t.Run("settlement_interrupted", func(t *testing.T) {
		var vmRef *VM
		readyCh := make(chan struct{})
		rt := NewRuntime(RuntimeSetup{})
		rt.StartFn = func(_ *Runtime, code Code, entryProto int, _ *ProgramOptions) (*Running, *Outcome) {
			vm := &VM{}
			vmRef = vm
			vm.CallMainFn = func(_ *VM, _ int) { close(readyCh) }
			return NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
		}

		p := NewProgram(rt, Code{Source: "wait()"}, nil)
		go func() {
			<-readyCh
			vmRef.Host.Tasks.Enqueue(TaskResult{
				PromiseID:  9,
				Settlement: Settlement{Kind: SettlementInterrupted},
			})
		}()

		_, err := p.RunResumable()
		if !errors.Is(err, ErrInterrupted) {
			t.Fatalf("RunResumable() error = %v, want ErrInterrupted", err)
		}
	})

	t.Run("context_cancellation", func(t *testing.T) {
		readyCh := make(chan struct{})
		rt := NewRuntime(RuntimeSetup{})
		rt.StartFn = func(_ *Runtime, code Code, entryProto int, _ *ProgramOptions) (*Running, *Outcome) {
			vm := &VM{
				CallMainFn: func(_ *VM, _ int) { close(readyCh) },
			}
			return NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
		}

		ctx, cancel := context.WithCancel(context.Background())
		p := NewProgram(rt, Code{Source: "forever()"}, nil)
		go func() {
			<-readyCh
			cancel()
		}()

		_, err := p.RunResumableAsync(ctx)
		if !errors.Is(err, ErrInterrupted) {
			t.Fatalf("RunResumableAsync() error = %v, want ErrInterrupted", err)
		}
	})
}

func TestTimeoutsWallAndCPUMeter(t *testing.T) {
	// Verify wall-clock and CPUMeter timeouts wake a parked run and fail with DiagnosticTimeout.
	for _, withCPU := range []bool{false, true} {
		name := "wall"
		if withCPU {
			name = "cpu_meter"
		}
		t.Run(name, func(t *testing.T) {
			rt := NewRuntime(RuntimeSetup{})
			rt.StartFn = func(_ *Runtime, code Code, entryProto int, _ *ProgramOptions) (*Running, *Outcome) {
				vm := &VM{
					Limits: Limits{TimeoutMS: u64Ptr(15)},
				}
				if withCPU {
					vm.CPU = &CPUMeter{
						WaitLeft: func(limit time.Duration) time.Duration {
							return limit
						},
					}
				}
				return NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
			}

			p := NewProgram(rt, Code{Source: "sleep()"}, nil)
			out, err := p.Run()
			if err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			if out.Err == nil || out.Err.Kind != DiagnosticTimeout {
				t.Fatalf("outcome = %+v, want DiagnosticTimeout", out)
			}
		})
	}
}

func TestOffloadWorkerAndPendingBlock(t *testing.T) {
	// Verify long compute stretches offload to the background worker and complete cleanly.
	t.Run("offload_compute", func(t *testing.T) {
		var steps atomic.Int32
		rt := NewRuntime(RuntimeSetup{Offload: true})
		rt.StartFn = func(_ *Runtime, code Code, entryProto int, _ *ProgramOptions) (*Running, *Outcome) {
			vm := &VM{
				ContinueFramesFn: func(v *VM) {
					n := steps.Add(1)
					if n == 1 {
						v.Host.EnsureOffload().Due = true
						v.Suspended = true
						return
					}
					v.Outcome = &Outcome{Value: "offloaded_ok"}
				},
			}
			return NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
		}

		p := NewProgram(rt, Code{Source: "heavy()"}, nil)
		out, err := p.RunAsync(context.Background())
		if err != nil {
			t.Fatalf("RunAsync() error = %v", err)
		}
		if out.Value != "offloaded_ok" || steps.Load() != 2 {
			t.Fatalf("unexpected offload result: out=%+v steps=%d", out, steps.Load())
		}
	})

	t.Run("cooperative_pending_block", func(t *testing.T) {
		var polls atomic.Int32
		var wall time.Duration
		rt := NewRuntime(RuntimeSetup{})
		rt.StartFn = func(_ *Runtime, code Code, entryProto int, _ *ProgramOptions) (*Running, *Outcome) {
			vm := &VM{
				Slice: &SliceTracker{Wall: &wall},
				CallMainFn: func(v *VM, _ int) {
					v.PendingBlock = &PendingBlock{
						WallSince: time.Now(),
						Poll: func() (bool, any, error) {
							if polls.Add(1) == 1 {
								time.AfterFunc(5*time.Millisecond, func() {
									v.Host.Tasks.Enqueue(TaskResult{PromiseID: 1})
								})
								return false, nil, nil
							}
							return true, "block_done", nil
						},
					}
				},
				ContinueFramesFn: func(v *VM) {
					if v.PendingBlock != nil && v.PendingBlock.HasResult {
						res := v.PendingBlock.Result
						v.PendingBlock = nil
						v.Outcome = &Outcome{Value: res}
					}
				},
			}
			return NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
		}

		p := NewProgram(rt, Code{Source: "block()"}, nil)
		out, err := p.Run()
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if out.Value != "block_done" || polls.Load() < 2 {
			t.Fatalf("unexpected block result: out=%+v polls=%d", out, polls.Load())
		}
	})
}

func TestSessionsSaveRestoreAndPanicGuard(t *testing.T) {
	// Verify multi-call sessions, save/restore validation, and panic recovery.
	var gcIdleCount atomic.Int32
	rt := NewRuntime(RuntimeSetup{})
	rt.StartFn = func(_ *Runtime, code Code, entryProto int, _ *ProgramOptions) (*Running, *Outcome) {
		vm := &VM{
			GCIdleFn: func(_ *VM) { gcIdleCount.Add(1) },
		}
		vm.Host.MetadataFn = func() any { return "meta" }
		return NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
	}

	sess := NewSession(rt, Code{Source: "let x = 1;"}, nil)
	out1 := sess.DriveSession(func(v *VM) {
		v.Outcome = &Outcome{Value: "call1"}
	})
	if out1.Value != "call1" {
		t.Fatalf("out1 = %+v, want call1", out1)
	}
	out2 := sess.DriveSession(func(v *VM) {
		v.Outcome = &Outcome{Value: "call2"}
	})
	if out2.Value != "call2" || gcIdleCount.Load() < 2 {
		t.Fatalf("out2 = %+v gcIdle=%d", out2, gcIdleCount.Load())
	}

	// Save the session and check Resume vs RestoreSession guards.
	snap, err := sess.SaveSession()
	if err != nil {
		t.Fatalf("SaveSession() error = %v", err)
	}
	if _, err := Resume(rt, &snap); err == nil || !strings.Contains(err.Error(), "Runtime::restore_session") {
		t.Fatalf("Resume() on session snapshot = %v, want restore_session error", err)
	}
	restored, err := RestoreSession(rt, &snap)
	if err != nil {
		t.Fatalf("RestoreSession() error = %v", err)
	}
	if restored.SessionVM() == nil {
		t.Fatal("expected restored session VM to be non-nil")
	}

	// Verify RestoreSession rejects a non-session snapshot.
	nonSessSnap := Snapshot{Header: SnapshotHeader{Code: "run()", IsSession: false}}
	if _, err := RestoreSession(rt, &nonSessSnap); err == nil || !strings.Contains(err.Error(), "Runtime::resume") {
		t.Fatalf("RestoreSession() on run snapshot = %v, want resume error", err)
	}

	// Verify DriveSessionGuarded turns panics into fatal ExecutionFailure and blocks SaveSession.
	panicked := sess.DriveSessionGuarded(func(_ *VM) {
		panic("boom")
	})
	if panicked.Err == nil || panicked.Err.Kind != DiagnosticExecutionFailure || panicked.Metadata != "meta" {
		t.Fatalf("unexpected guarded panic outcome: %+v", panicked)
	}
	if _, err := sess.SaveSession(); err == nil || !strings.Contains(err.Error(), "The session failed, so it can't be saved:") {
		t.Fatalf("SaveSession() after panic = %v, want failed-session error", err)
	}

	// Live sessions initialize LiveRoots and disable round trips.
	live := NewLiveSession(rt, Code{Source: "live()"}, nil)
	if live.SessionVM() == nil || live.SessionVM().Live == nil {
		t.Fatal("expected LiveRoots to be initialized on live session")
	}
	if live.roundTripsEnabled(live.SessionVM()) {
		t.Fatal("expected round trips to be disabled on live session")
	}
}

func TestRoundTripModeAndMemoryLimitSkipLaunch(t *testing.T) {
	// Verify round-trip mode restores into a fresh VM and doubles its interval.
	t.Run("round_trip_swap", func(t *testing.T) {
		var restoreCount atomic.Int32
		rt := NewRuntime(RuntimeSetup{})
		rt.StartFn = func(_ *Runtime, code Code, entryProto int, _ *ProgramOptions) (*Running, *Outcome) {
			vm := &VM{
				ContinueFramesFn: func(v *VM) {
					v.Suspended = true
				},
			}
			return NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
		}
		rt.StartForResumeFn = func(_ *Runtime, header SnapshotHeader) (*Running, error) {
			restoreCount.Add(1)
			vm := &VM{
				ContinueFramesFn: func(v *VM) {
					v.Outcome = &Outcome{Value: "after_roundtrip"}
				},
			}
			return New(vm, header.Code, header.TypeScript), nil
		}

		p := NewProgram(rt, Code{Source: "loop()"}, nil)
		p.roundTripOverride = new(true)
		out, err := p.Run()
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if out.Value != "after_roundtrip" || restoreCount.Load() != 1 {
			t.Fatalf("unexpected roundtrip result: out=%+v restores=%d", out, restoreCount.Load())
		}
	})

	// Queued host calls must not launch when the VM stopped due to MemoryLimitExceeded.
	t.Run("memory_limit_skips_queued_calls", func(t *testing.T) {
		var launched atomic.Bool
		rt := NewRuntime(RuntimeSetup{})
		rt.StartFn = func(_ *Runtime, code Code, entryProto int, _ *ProgramOptions) (*Running, *Outcome) {
			vm := &VM{
				ContinueFramesFn: func(v *VM) {
					v.Host.Queued = append(v.Host.Queued, func(_ *VM) {
						launched.Store(true)
					})
					v.Fatal = &Diagnostic{
						Kind:    DiagnosticMemoryLimitExceeded,
						Message: "out of memory",
					}
				},
			}
			return NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
		}

		p := NewProgram(rt, Code{Source: "oom()"}, nil)
		out, err := p.Run()
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if launched.Load() {
			t.Fatal("expected queued host call not to launch after MemoryLimitExceeded")
		}
		if out.Err == nil || out.Err.Kind != DiagnosticMemoryLimitExceeded {
			t.Fatalf("outcome = %+v, want MemoryLimitExceeded", out)
		}
	})
}

// ---------------------------------------------------------------------------
// Shared helpers for the extended coverage tests.
// ---------------------------------------------------------------------------

func newTestProgram(vm *VM) (*Program, *Running) {
	r := New(vm, "code", false)
	return newProgramWithState(NewRuntime(RuntimeSetup{}), stateRunning, r, nil), r
}

func waitUntil(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not reached before deadline")
		}
		time.Sleep(100 * time.Microsecond)
	}
}

func spinUntilRequested(v *VM) {
	for !v.Host.Shared.Requested() {
		time.Sleep(50 * time.Microsecond)
	}
}

func assertJobsClosed(t *testing.T, w *offloadWorker) {
	t.Helper()
	if !w.closed {
		t.Fatal("expected worker to be marked closed")
	}
	select {
	case _, ok := <-w.jobs:
		if ok {
			t.Fatal("expected worker jobs channel to be closed")
		}
	default:
		t.Fatal("expected worker jobs channel to be closed, but it is open")
	}
}

func TestCloseReclaimsAwayWorkerAndAbandonsBlock(t *testing.T) {
	// Close while a compute stretch is away must request a stop, reclaim the VM,
	// abandon its pending block, clear its tasks, and shut the worker down.
	started := make(chan struct{})
	vm := &VM{ContinueFramesFn: func(v *VM) {
		v.PendingBlock = &PendingBlock{}
		close(started)
		spinUntilRequested(v)
	}}
	p, r := newTestProgram(vm)
	vm.Host.Tasks.SetParent(func() {})

	// Dispatch the run to an offload worker and wait until it is executing away.
	w := spawnOffloadWorker()
	p.worker = w
	p.state = stateAway
	p.running = nil
	w.compute(r)
	<-started

	p.Close()
	if vm.Host.AbandonedBlocks != 1 || vm.PendingBlock != nil {
		t.Fatalf("AbandonedBlocks=%d PendingBlock=%v, want 1 and nil", vm.Host.AbandonedBlocks, vm.PendingBlock)
	}
	if vm.Host.Tasks.ParentWaker() != nil {
		t.Fatal("expected reclaimed VM tasks to be cleared")
	}
	if p.worker != nil || p.state != stateDone || p.running != nil {
		t.Fatalf("unexpected program state after Close: worker=%v state=%v", p.worker, p.state)
	}
	if len(w.done) != 0 {
		t.Fatal("expected reclaimed run to be drained from the done channel")
	}
	assertJobsClosed(t, w)
}

func TestCloseIdleWorkerAndPendingBlock(t *testing.T) {
	// Close on a running program closes an idle worker and abandons a pending block.
	vm := &VM{PendingBlock: &PendingBlock{}}
	p, _ := newTestProgram(vm)
	vm.Host.Tasks.SetParent(func() {})
	w := spawnOffloadWorker()
	p.worker = w
	p.scheduleWake(time.Hour)

	p.Close()
	if vm.Host.AbandonedBlocks != 1 || vm.PendingBlock != nil || vm.Host.Tasks.ParentWaker() != nil {
		t.Fatalf("unexpected VM after Close: abandoned=%d pb=%v", vm.Host.AbandonedBlocks, vm.PendingBlock)
	}
	if p.worker != nil || p.timer != nil || p.state != stateDone || p.running != nil {
		t.Fatal("expected Close to release worker, timer, and running state")
	}
	assertJobsClosed(t, w)

	// A second Close is a no-op.
	p.Close()
	if vm.Host.AbandonedBlocks != 1 || p.state != stateDone {
		t.Fatal("second Close must not change state")
	}
}

func TestRunResumableAsyncCancelWhileAway(t *testing.T) {
	// Cancelling the context while the compute stretch is offloaded must reclaim the
	// VM from the worker, abandon its pending block, and report ErrInterrupted.
	started := make(chan struct{})
	var vmRef *VM
	rt := NewRuntime(RuntimeSetup{Offload: true})
	rt.StartFn = func(_ *Runtime, code Code, entryProto int, _ *ProgramOptions) (*Running, *Outcome) {
		// Configure a VM that triggers offload on step 1 and spins on the worker on step 2.
		steps := 0
		vm := &VM{ContinueFramesFn: func(v *VM) {
			// Offload on the first step, then park on the worker until requested to stop.
			steps++
			if steps == 1 {
				v.Host.EnsureOffload().Due = true
				v.Suspended = true
				return
			}
			v.PendingBlock = &PendingBlock{}
			close(started)
			spinUntilRequested(v)
		}}
		vmRef = vm
		return NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
	}

	p := NewProgram(rt, Code{Source: "spin()"}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-started
		cancel()
	}()

	res, err := p.RunResumableAsync(ctx)
	if !errors.Is(err, ErrInterrupted) || res.Outcome != nil {
		t.Fatalf("RunResumableAsync() = %+v, %v; want ErrInterrupted", res, err)
	}
	if vmRef.Host.AbandonedBlocks != 1 || vmRef.PendingBlock != nil {
		t.Fatalf("AbandonedBlocks=%d PendingBlock=%v, want 1 and nil", vmRef.Host.AbandonedBlocks, vmRef.PendingBlock)
	}
	if p.worker != nil || p.state != stateDone {
		t.Fatalf("worker=%v state=%v, want nil and done", p.worker, p.state)
	}
	if p.shared.finished == nil || p.shared.finished.Outcome.Err.Message != "The run was interrupted." {
		t.Fatalf("unexpected finished outcome: %+v", p.shared.finished)
	}
}

func TestHandleOffloadStop(t *testing.T) {
	vm := &VM{}
	p, r := newTestProgram(vm)

	// Each guard condition independently prevents offloading.
	if p.handleOffloadStop(r) {
		t.Fatal("not suspended must not offload")
	}
	vm.Suspended = true
	if p.handleOffloadStop(r) {
		t.Fatal("nil Offload must not offload")
	}
	vm.Host.EnsureOffload()
	if p.handleOffloadStop(r) {
		t.Fatal("Offload.Due=false must not offload")
	}

	// A pending suspend request takes priority over offload and consumes Due.
	vm.Host.Offload.Due = true
	p.shared.requested.Store(true)
	if p.handleOffloadStop(r) || p.worker != nil || p.moveAway || vm.Host.Offload.Due || !vm.Suspended {
		t.Fatal("pending suspend request must take priority over offload and clear Due")
	}
	p.shared.requested.Store(false)

	// Offload spawns a worker, clears the stop, and requests a move away.
	vm.Host.Offload.Due = true
	vm.SuspendWanted = true
	if !p.handleOffloadStop(r) {
		t.Fatal("expected offload stop to be handled")
	}
	if vm.Host.Offload.Due || vm.Suspended || vm.SuspendWanted || p.worker == nil || !p.moveAway || !p.offload {
		t.Fatalf("unexpected state after offload: due=%v susp=%v wanted=%v worker=%v move=%v off=%v",
			vm.Host.Offload.Due, vm.Suspended, vm.SuspendWanted, p.worker, p.moveAway, p.offload)
	}

	// An existing worker is reused.
	w := p.worker
	vm.Suspended = true
	vm.Host.Offload.Due = true
	if !p.handleOffloadStop(r) || p.worker != w {
		t.Fatal("expected existing worker to be reused")
	}
	p.Close()
	assertJobsClosed(t, w)
}

func TestRefusedSuspendClearsOffloadDue(t *testing.T) {
	// A suspend request that wins over an offload-due stop and is then refused
	// must not leave Offload.Due set to trigger a false offload on a later stop.
	vm := &VM{}
	p, r := newTestProgram(vm)
	p.rt.CaptureFn = func(*VM, CaptureParams) (Snapshot, *Refusal) {
		return Snapshot{}, &Refusal{Kind: RefusalOther, Message: "unserializable closure"}
	}

	// Arm both an offload-due stop and a pending suspend request.
	vm.Host.EnsureOffload().Due = true
	vm.Suspended = true
	p.shared.mu.Lock()
	p.shared.hasRequest = true
	p.shared.mu.Unlock()
	p.shared.requested.Store(true)

	if p.handleOffloadStop(r) {
		t.Fatal("pending suspend request must take priority over offload")
	}
	if vm.Host.Offload.Due {
		t.Fatal("Offload.Due must be consumed even when suspend takes priority")
	}
	if got := p.checkpoint(); got != nil {
		t.Fatalf("checkpoint() = %+v, want nil for refused suspend", got)
	}
	p.shared.mu.Lock()
	replyErr := p.shared.replyErr
	p.shared.mu.Unlock()
	if replyErr == nil || p.state != stateRunning || p.running != r {
		t.Fatalf("expected refused suspend leaving run alive, err=%v state=%v", replyErr, p.state)
	}

	// A later ordinary stop must not be mistaken for an offload-due stop.
	vm.Suspended = true
	if p.handleOffloadStop(r) || p.worker != nil || p.moveAway || p.offload {
		t.Fatal("stale Offload.Due must not trigger offload on a later stop")
	}
}

func TestSuspendTakesPriorityOverOffload(t *testing.T) {
	// With a suspend request pending, an offload-due stop is answered as a suspension.
	rt := NewRuntime(RuntimeSetup{Offload: true})
	rt.StartFn = func(_ *Runtime, code Code, entryProto int, _ *ProgramOptions) (*Running, *Outcome) {
		vm := &VM{ContinueFramesFn: func(v *VM) {
			v.Host.EnsureOffload().Due = true
			v.Suspended = true
		}}
		return NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
	}
	p := NewProgram(rt, Code{Source: "busy()"}, nil)
	susp := p.Suspender()
	suspCh := make(chan RunOutcome, 1)
	go func() {
		res, err := susp.Suspend(nil)
		if err != nil {
			t.Errorf("Suspend() error = %v", err)
		}
		suspCh <- res
	}()
	waitUntil(t, p.shared.Requested)

	res, err := p.RunResumableAsync(context.Background())
	if err != nil || !res.IsSuspended() {
		t.Fatalf("RunResumableAsync() = %+v, %v; want suspended", res, err)
	}
	if got := <-suspCh; !got.IsSuspended() {
		t.Fatalf("Suspend() = %+v, want suspended", got)
	}
	if p.worker != nil {
		t.Fatal("no offload worker should have been spawned")
	}
}

func TestLaunchQueuedCalls(t *testing.T) {
	t.Run("fifo_and_continue", func(t *testing.T) {
		// Multiple queued calls launch in FIFO order (nil entries skipped) and the run continues.
		var order []int
		steps := 0
		rt := NewRuntime(RuntimeSetup{})
		rt.StartFn = func(_ *Runtime, code Code, entryProto int, _ *ProgramOptions) (*Running, *Outcome) {
			launch := func(n int) func(*VM) {
				return func(_ *VM) { order = append(order, n) }
			}
			vm := &VM{ContinueFramesFn: func(v *VM) {
				steps++
				if steps == 1 {
					v.Host.Queued = []func(*VM){launch(1), nil, launch(2), launch(3)}
					return
				}
				v.Outcome = &Outcome{Value: len(order)}
			}}
			return NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
		}
		out, err := NewProgram(rt, Code{Source: "q()"}, nil).Run()
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if len(order) != 3 || order[0] != 1 || order[1] != 2 || order[2] != 3 {
			t.Fatalf("launch order = %v, want [1 2 3]", order)
		}
		if steps != 2 || out.Value != 3 {
			t.Fatalf("steps=%d out=%+v; want 2 steps and value 3", steps, out)
		}
	})

	t.Run("return_conditions", func(t *testing.T) {
		vm := &VM{}
		p, r := newTestProgram(vm)
		if p.launchQueuedCalls(r) {
			t.Fatal("empty queue must not continue")
		}
		cases := []struct {
			name string
			fn   func(*VM)
			want bool
		}{
			{"plain", func(*VM) {}, true},
			{"outcome", func(v *VM) { v.Outcome = &Outcome{} }, false},
			{"fatal", func(v *VM) { v.Fatal = &Diagnostic{} }, false},
			{"suspended", func(v *VM) { v.Suspended = true }, false},
		}
		for _, tc := range cases {
			vm.Outcome, vm.Fatal, vm.Suspended = nil, nil, false
			vm.Host.Queued = []func(*VM){tc.fn}
			if got := p.launchQueuedCalls(r); got != tc.want || vm.Host.Queued != nil {
				t.Fatalf("%s: launchQueuedCalls() = %v, want %v (queue=%v)", tc.name, got, tc.want, vm.Host.Queued)
			}
		}

		// A non-memory fatal still launches queued calls.
		launched := false
		vm.Outcome, vm.Suspended = nil, false
		vm.Fatal = &Diagnostic{Kind: DiagnosticExecutionFailure}
		vm.Host.Queued = []func(*VM){func(*VM) { launched = true }}
		if p.launchQueuedCalls(r) || !launched {
			t.Fatalf("non-memory fatal: launched=%v, want true and no continue", launched)
		}
	})
}

func TestMaybeRoundTripAtHostStop(t *testing.T) {
	t.Run("guards", func(t *testing.T) {
		vm := &VM{}
		p, r := newTestProgram(vm)
		vm.Host.Calls = []*HostCall{{ID: 1, Path: "fetch"}}
		p.roundTripOverride = new(false)
		if p.maybeRoundTripAtHostStop(r) != nil || vm.SuspendWanted || vm.Suspended {
			t.Fatal("disabled round trips must not checkpoint")
		}
		p.roundTripOverride = new(true)
		vm.Host.Calls = nil
		if p.maybeRoundTripAtHostStop(r) != nil || vm.SuspendWanted || vm.Suspended || p.running != r {
			t.Fatal("no host calls must not checkpoint")
		}
	})

	t.Run("parks_on_restored_vm", func(t *testing.T) {
		// A host stop with in-flight calls round trips into a fresh VM; the driver must
		// then register its wake callback on the restored VM, not the detached one.
		call := &HostCall{ID: 1, Path: "fetch"}
		freshCh := make(chan *VM, 1)
		restores := 0
		rt := NewRuntime(RuntimeSetup{})
		rt.StartFn = func(_ *Runtime, code Code, entryProto int, _ *ProgramOptions) (*Running, *Outcome) {
			vm := &VM{CallMainFn: func(v *VM, _ int) {
				v.Host.Calls = append(v.Host.Calls, call)
			}}
			return NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
		}
		rt.StartForResumeFn = func(_ *Runtime, h SnapshotHeader) (*Running, error) {
			restores++
			vm := &VM{ContinueFramesFn: func(v *VM) {
				if len(v.Inbox) > 0 {
					v.Outcome = &Outcome{Value: v.Inbox[0].Settlement.Value}
				}
			}}
			freshCh <- vm
			return New(vm, h.Code, h.TypeScript), nil
		}
		p := NewProgram(rt, Code{Source: "await fetch()"}, nil)
		p.roundTripOverride = new(true)
		go func() {
			vm := <-freshCh
			vm.Host.Tasks.Enqueue(TaskResult{PromiseID: 1, Settlement: Settlement{Value: "fresh"}})
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		out, err := p.RunAsync(ctx)
		if err != nil {
			t.Fatalf("RunAsync() error = %v (driver likely parked on the detached VM)", err)
		}
		if out.Value != "fresh" || restores != 1 || !call.Detached.Load() {
			t.Fatalf("out=%+v restores=%d detached=%v", out, restores, call.Detached.Load())
		}
	})

	t.Run("pending_request_suspends", func(t *testing.T) {
		// A suspend request answered at the host-stop checkpoint ends the run suspended.
		rt := NewRuntime(RuntimeSetup{})
		rt.StartFn = func(_ *Runtime, code Code, entryProto int, _ *ProgramOptions) (*Running, *Outcome) {
			vm := &VM{CallMainFn: func(v *VM, _ int) {
				v.Host.Calls = []*HostCall{{ID: 3, Path: "fetch"}}
			}}
			return NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
		}
		p := NewProgram(rt, Code{Source: "s()"}, nil)
		p.roundTripOverride = new(true)
		p.shared.hasRequest = true
		p.shared.requested.Store(true)
		res, err := p.RunResumable()
		if err != nil || !res.IsSuspended() || res.Suspended.State.Header.Code != "s()" {
			t.Fatalf("RunResumable() = %+v, %v; want suspended", res, err)
		}

		// Run reports a suspended run as a failure outcome.
		p2 := NewProgram(rt, Code{Source: "s()"}, nil)
		p2.roundTripOverride = new(true)
		p2.shared.hasRequest = true
		p2.shared.requested.Store(true)
		out, err := p2.Run()
		if err != nil || out.Err == nil || !strings.Contains(out.Err.Message, "run_resumable") {
			t.Fatalf("Run() = %+v, %v; want suspended failure", out, err)
		}
	})

	t.Run("restore_failure_fails_run", func(t *testing.T) {
		// A failed restore during a host-stop round trip fails the run instead of parking.
		rt := NewRuntime(RuntimeSetup{})
		rt.StartFn = func(_ *Runtime, code Code, entryProto int, _ *ProgramOptions) (*Running, *Outcome) {
			vm := &VM{CallMainFn: func(v *VM, _ int) {
				v.Host.Calls = []*HostCall{{ID: 1, Path: "fetch"}}
			}}
			return NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
		}
		rt.RestoreFn = func(*VM, *Snapshot) error { return errors.New("corrupt") }
		p := NewProgram(rt, Code{Source: "x()"}, nil)
		p.roundTripOverride = new(true)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		out, err := p.RunAsync(ctx)
		if err != nil {
			t.Fatalf("RunAsync() error = %v (driver likely parked instead of failing)", err)
		}
		if out.Err == nil || out.Err.Kind != DiagnosticExecutionFailure || out.Err.Message != "Round trip failed: corrupt" {
			t.Fatalf("outcome = %+v, want round trip failure", out)
		}
	})
}

func TestShouldSkipRoundTrip(t *testing.T) {
	vm := &VM{}
	p, r := newTestProgram(vm)

	r.skip = 2
	if !p.shouldSkipRoundTrip(r) || r.skip != 1 || r.roundTripEvery != RoundTripTicks {
		t.Fatalf("skip debt: skip=%d every=%d", r.skip, r.roundTripEvery)
	}
	if !p.shouldSkipRoundTrip(r) || r.skip != 0 {
		t.Fatalf("skip debt second: skip=%d", r.skip)
	}
	if p.shouldSkipRoundTrip(r) || r.roundTripEvery != RoundTripTicks {
		t.Fatal("no debt, no calls, no blocker must not skip")
	}

	vm.Host.Calls = []*HostCall{{ID: 1, Path: "fetch"}}
	if p.shouldSkipRoundTrip(r) {
		t.Fatal("named host calls must not skip")
	}
	vm.Host.Calls = append(vm.Host.Calls, &HostCall{ID: 2, Path: ""})
	if !p.shouldSkipRoundTrip(r) || r.roundTripEvery != 2*RoundTripTicks {
		t.Fatalf("unnamed call: every=%d, want %d", r.roundTripEvery, 2*RoundTripTicks)
	}

	vm.Host.Calls = nil
	vm.Host.RoundTripBlocker = true
	if !p.shouldSkipRoundTrip(r) || r.roundTripEvery != 4*RoundTripTicks {
		t.Fatalf("blocker: every=%d, want %d", r.roundTripEvery, 4*RoundTripTicks)
	}
	r.roundTripEvery = RoundTripMax
	if !p.shouldSkipRoundTrip(r) || r.roundTripEvery != RoundTripMax {
		t.Fatalf("blocker at max: every=%d, want %d", r.roundTripEvery, RoundTripMax)
	}
}

func TestCheckpointSkipsRoundTrip(t *testing.T) {
	// Without a suspend request, checkpoint returns nil and never captures a
	// snapshot while shouldSkipRoundTrip reports true.
	cases := []struct {
		name  string
		setup func(vm *VM, r *Running)
	}{
		{"skip_debt", func(_ *VM, r *Running) { r.skip = 1 }},
		{"round_trip_blocker", func(vm *VM, _ *Running) { vm.Host.RoundTripBlocker = true }},
		{"unnamed_host_call", func(vm *VM, _ *Running) {
			vm.Host.Calls = []*HostCall{{ID: 1, Path: "fetch"}, {ID: 2, Path: ""}}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Verify checkpoint skips snapshot capture when round-trip skip conditions apply.
			vm := &VM{}
			p, r := newTestProgram(vm)
			captured := false
			p.rt.CaptureFn = func(*VM, CaptureParams) (Snapshot, *Refusal) {
				captured = true
				return Snapshot{}, nil
			}
			tc.setup(vm, r)
			vm.Suspended = true
			vm.SuspendWanted = true
			if got := p.checkpoint(); got != nil {
				t.Fatalf("checkpoint() = %+v, want nil", got)
			}
			if captured {
				t.Fatal("captureSnapshot must not be called when the round trip is skipped")
			}
			if vm.Suspended || vm.SuspendWanted || p.state != stateRunning || p.running != r {
				t.Fatal("skipped checkpoint must clear stop flags and keep the run alive")
			}
		})
	}
}

func TestPerformRoundTrip(t *testing.T) {
	snap := Snapshot{Header: SnapshotHeader{Code: "c"}, Data: []byte("abc")}

	t.Run("refusal_and_decode_error_keep_running", func(t *testing.T) {
		vm := &VM{}
		p, r := newTestProgram(vm)
		p.performRoundTrip(r, snap, &Refusal{Kind: RefusalOther}, 0)
		if p.running != r || vm.Fatal != nil {
			t.Fatal("capture refusal must leave the run untouched")
		}
		p.rt.FromBytesFn = func([]byte) (Snapshot, error) { return Snapshot{}, errors.New("decode") }
		p.performRoundTrip(r, snap, nil, 0)
		if p.running != r || vm.Fatal != nil || vm.Host.Suspending.Load() {
			t.Fatal("decode error must leave the run untouched")
		}
	})

	t.Run("restore_error_sets_fatal", func(t *testing.T) {
		vm := &VM{}
		p, r := newTestProgram(vm)
		p.rt.RestoreFn = func(*VM, *Snapshot) error { return errors.New("bad state") }
		p.performRoundTrip(r, snap, nil, 0)
		if p.running != r || vm.Fatal == nil || vm.Fatal.Kind != DiagnosticExecutionFailure ||
			vm.Fatal.Message != "Round trip failed: bad state" {
			t.Fatalf("Fatal = %+v, want round trip failure", vm.Fatal)
		}
	})

	t.Run("swap_fresh_vm", func(t *testing.T) {
		call := &HostCall{ID: 1, Path: "fetch"}
		vm := &VM{HeapLen: 1700, SnapshotBaseHeap: 100}
		vm.Host.Calls = []*HostCall{call}
		p, r := newTestProgram(vm)
		p.rt.ToBytesFn = func(*Snapshot) []byte { return make([]byte, 2*roundTripBytesDivisor) }
		p.performRoundTrip(r, snap, nil, 3*time.Second)
		fresh := p.running
		if fresh == r || fresh.skip != 4 || fresh.ActiveBefore != 3*time.Second ||
			fresh.roundTripEvery != 2*RoundTripTicks || fresh.VM.Host.Shared != p.shared || !fresh.resumed() {
			t.Fatalf("unexpected fresh run: %+v", fresh)
		}
		if !call.Detached.Load() || !vm.Host.Suspending.Load() || vm.Host.Calls != nil {
			t.Fatal("expected old run's calls to be detached")
		}

		// A heap below its snapshot base clamps to zero instead of wrapping.
		vm2 := &VM{HeapLen: 0, SnapshotBaseHeap: 5000}
		p2, r2 := newTestProgram(vm2)
		r2.roundTripEvery = RoundTripMax
		p2.performRoundTrip(r2, snap, nil, 0)
		if p2.running.skip != 0 || p2.running.roundTripEvery != RoundTripMax {
			t.Fatalf("clamped skip=%d every=%d", p2.running.skip, p2.running.roundTripEvery)
		}
	})

	t.Run("capture_refusal_in_checkpoint", func(t *testing.T) {
		vm := &VM{Suspended: true}
		p, r := newTestProgram(vm)
		p.rt.CaptureFn = func(*VM, CaptureParams) (Snapshot, *Refusal) {
			return Snapshot{}, &Refusal{Kind: RefusalOther, Message: "no"}
		}
		if p.checkpoint() != nil || p.running != r || vm.Fatal != nil || vm.Suspended {
			t.Fatal("capture refusal during round trip must keep the run going")
		}
	})
}

func TestAnswerSuspendRequest(t *testing.T) {
	t.Run("refusals_leave_run_alive", func(t *testing.T) {
		stepCh := make(chan struct{})
		releaseCh := make(chan struct{})
		var captures atomic.Int32
		rt := NewRuntime(RuntimeSetup{})
		rt.CaptureFn = func(_ *VM, params CaptureParams) (Snapshot, *Refusal) {
			switch captures.Add(1) {
			case 1:
				return Snapshot{}, &Refusal{Kind: RefusalRunning, Calls: []RefusalCall{{CallID: 7, Path: "fetch"}}}
			case 2:
				return Snapshot{}, &Refusal{Kind: RefusalOther, Message: "closure"}
			}
			return Snapshot{Data: []byte(params.Code)}, nil
		}
		rt.StartFn = func(_ *Runtime, code Code, entryProto int, _ *ProgramOptions) (*Running, *Outcome) {
			vm := &VM{}
			vm.Host.RunID = "r9"
			vm.CallMainFn = func(*VM, int) { close(stepCh) }
			vm.ContinueFramesFn = func(v *VM) {
				if v.Host.Shared.Requested() {
					v.Suspended = true
					return
				}
				select {
				case <-releaseCh:
					v.Outcome = &Outcome{Value: "completed"}
				default:
				}
			}
			return NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
		}

		p := NewProgram(rt, Code{Source: "r()"}, nil)
		susp := p.Suspender()
		doneCh := make(chan RunOutcome, 1)
		go func() {
			res, err := p.RunResumable()
			if err != nil {
				t.Errorf("RunResumable() error = %v", err)
			}
			doneCh <- res
		}()
		<-stepCh

		_, err := susp.Suspend(nil)
		var se *SuspendError
		if !errors.As(err, &se) || se.Message != "The run can't be suspended while fetch is running." ||
			len(se.Running) != 1 || se.Running[0] != (RunningCall{Key: "r9:7", Path: "fetch"}) {
			t.Fatalf("RefusalRunning: err = %#v", err)
		}
		_, err = susp.Suspend(nil)
		if !errors.As(err, &se) || se.Message != "The run's state couldn't be saved: closure" || se.Running != nil {
			t.Fatalf("RefusalOther: err = %#v", err)
		}

		close(releaseCh)
		p.signalWake()
		if res := <-doneCh; !res.IsDone() || res.Outcome.Value != "completed" {
			t.Fatalf("expected run to complete after refusals, got %+v", res)
		}
	})

	t.Run("closes_idle_worker", func(t *testing.T) {
		// A successful suspend must shut down an idle offload worker.
		vm := &VM{}
		p, r := newTestProgram(vm)
		w := spawnOffloadWorker()
		p.worker = w
		res := p.answerSuspendRequest(r, Snapshot{Data: []byte("s")}, nil, new(10))
		if res == nil || !res.IsSuspended() || p.worker != nil || p.state != stateDone || p.running != nil {
			t.Fatalf("answerSuspendRequest() = %+v; worker=%v state=%v", res, p.worker, p.state)
		}
		assertJobsClosed(t, w)
		if p.shared.finished == nil || !p.shared.finished.IsSuspended() {
			t.Fatal("expected shared outcome to record the suspension")
		}
	})
}

type hookCounts struct {
	drive, gcPoint, gcIdle, heapPoint, heapWait int
}

func hookedVM(c *hookCounts) *VM {
	return &VM{
		GCPending:        true,
		HeapMeterEnabled: true,
		DriveFn:          func(*VM) { c.drive++ },
		GCPointFn:        func(*VM) { c.gcPoint++ },
		GCIdleFn:         func(*VM) { c.gcIdle++ },
		HeapPointFn:      func(_ *VM, delta int) { c.heapPoint++ },
		HeapWaitFn:       func(*VM) { c.heapWait++ },
	}
}

func TestRunOrOffloadSafePointHooks(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*VM)
		frame func(*VM)
		want  hookCounts
	}{
		{"idle", nil, nil, hookCounts{1, 1, 1, 1, 1}},
		{"suspended", nil, func(v *VM) { v.Suspended = true }, hookCounts{0, 1, 0, 1, 0}},
		{"outcome", nil, func(v *VM) { v.Outcome = &Outcome{} }, hookCounts{1, 1, 0, 0, 0}},
		{"fatal", nil, func(v *VM) { v.Fatal = &Diagnostic{} }, hookCounts{1, 0, 0, 0, 0}},
		{"meters_off", func(v *VM) { v.GCPending, v.HeapMeterEnabled = false, false }, nil, hookCounts{1, 0, 1, 0, 0}},
		{"resolved_block_kept", func(v *VM) { v.PendingBlock = &PendingBlock{HasResult: true} }, nil, hookCounts{0, 0, 0, 0, 0}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var c hookCounts
			vm := hookedVM(&c)
			cooperative := false
			vm.ContinueFramesFn = func(v *VM) {
				cooperative = v.CooperativeBlock
				if tc.frame != nil {
					tc.frame(v)
				}
			}
			if tc.setup != nil {
				tc.setup(vm)
			}
			p, r := newTestProgram(vm)
			now := time.Now()
			vm.Host.EnsureOffload().At = &now
			if p.runOrOffload(r) {
				t.Fatal("runOrOffload must not move away without a worker")
			}
			if c != tc.want {
				t.Fatalf("hook counts = %+v, want %+v", c, tc.want)
			}
			if !cooperative || vm.CooperativeBlock || vm.Host.Offload.At != nil {
				t.Fatalf("cooperative=%v after=%v offloadAt=%v", cooperative, vm.CooperativeBlock, vm.Host.Offload.At)
			}
		})
	}

	t.Run("unresolved_block_skips_compute", func(t *testing.T) {
		var c hookCounts
		vm := hookedVM(&c)
		called := false
		vm.ContinueFramesFn = func(*VM) { called = true }
		vm.PendingBlock = &PendingBlock{}
		p, r := newTestProgram(vm)
		p.moveAway = true
		if p.runOrOffload(r) || called || c != (hookCounts{}) || !p.moveAway {
			t.Fatal("unresolved block must skip compute entirely")
		}
	})

	t.Run("move_away_without_worker_runs_locally", func(t *testing.T) {
		var c hookCounts
		vm := hookedVM(&c)
		p, r := newTestProgram(vm)
		p.moveAway = true
		if p.runOrOffload(r) || p.moveAway || c.drive != 1 || p.state != stateRunning {
			t.Fatal("move away without a worker must run locally and clear the request")
		}
	})

	t.Run("move_away_to_worker", func(t *testing.T) {
		vm := &VM{CPU: &CPUMeter{InFlight: true}}
		driven := false
		vm.DriveFn = func(*VM) { driven = true }
		p, r := newTestProgram(vm)
		w := spawnOffloadWorker()
		p.worker = w
		p.moveAway = true
		now := time.Now()
		vm.Host.EnsureOffload().At = &now
		if !p.runOrOffload(r) || p.state != stateAway || p.running != nil || p.moveAway {
			t.Fatal("expected run to move away to the worker")
		}
		if back := <-w.doneChan(); back != r || !driven || vm.CPU.InFlight || vm.Host.Offload.At != nil {
			t.Fatalf("worker stretch: back=%v driven=%v inflight=%v", back == r, driven, vm.CPU.InFlight)
		}
		w.close()
	})
}

func TestPrepareStepHooks(t *testing.T) {
	t.Run("first_step_initializes", func(t *testing.T) {
		var restarts, mains, entry int
		var every uint32
		cooperative := false
		wall := time.Duration(0)
		vm := &VM{
			CPU:              &CPUMeter{},
			Slice:            &SliceTracker{Wall: &wall},
			StackBudget:      1,
			RestartCallsFn:   func(*VM) { restarts++ },
			StartRoundTripFn: func(_ *VM, n uint32) { every = n },
			CallMainFn: func(v *VM, e int) {
				mains++
				entry = e
				cooperative = v.CooperativeBlock
			},
		}
		r := NewWithEntry(vm, "code", 3, false)
		p := newProgramWithState(NewRuntime(RuntimeSetup{}), stateRunning, r, nil)
		p.roundTripOverride = new(true)
		p.offload = true
		r.ActiveBefore = 2 * time.Second
		r.Carried = Carried{SliceUsed: 5 * time.Millisecond, WaitElapsed: time.Millisecond}

		if p.prepareStep(r) {
			t.Fatal("prepareStep must not stop")
		}
		if restarts != 1 || mains != 1 || entry != 3 || every != RoundTripTicks || !cooperative || vm.CooperativeBlock {
			t.Fatalf("restarts=%d mains=%d entry=%d every=%d coop=%v", restarts, mains, entry, every, cooperative)
		}
		if wall != 5*time.Millisecond || vm.CPU.Active != 2*time.Second || vm.CPU.Carried != r.Carried || !vm.CPU.InFlight {
			t.Fatalf("wall=%v cpu=%+v", wall, vm.CPU)
		}
		if time.Since(vm.Start) < 2*time.Second || vm.StackBudget != DefaultRunStackBudget {
			t.Fatalf("start=%v stack=%d", vm.Start, vm.StackBudget)
		}
		if vm.Host.Offload == nil || vm.Host.Offload.At == nil {
			t.Fatal("expected offload deadline to be armed")
		}

		// Subsequent steps do not re-run first-step initialization.
		if p.prepareStep(r) || restarts != 1 || mains != 1 {
			t.Fatal("first-step hooks must run only once")
		}
	})

	t.Run("no_main_when_resumed_or_framed", func(t *testing.T) {
		for _, vm := range []*VM{{Resumed: true}, {Frames: 1}} {
			mains, restarts, roundTrips := 0, 0, 0
			vm.CallMainFn = func(*VM, int) { mains++ }
			vm.RestartCallsFn = func(*VM) { restarts++ }
			vm.StartRoundTripFn = func(*VM, uint32) { roundTrips++ }
			p, r := newTestProgram(vm)
			p.roundTripOverride = new(false)
			p.prepareStep(r)
			if mains != 0 || restarts != 1 || roundTrips != 0 {
				t.Fatalf("mains=%d restarts=%d roundTrips=%d", mains, restarts, roundTrips)
			}
		}
		// A nil CallMainFn is tolerated.
		p, r := newTestProgram(&VM{})
		if p.prepareStep(r) || !r.started {
			t.Fatal("nil CallMainFn must be tolerated")
		}
	})

	t.Run("waiting_block_accounts_wall_and_skips_offload", func(t *testing.T) {
		wall := time.Duration(0)
		since := time.Now().Add(-20 * time.Millisecond)
		vm := &VM{Slice: &SliceTracker{Wall: &wall}, PendingBlock: &PendingBlock{WallSince: since}}
		p, r := newTestProgram(vm)
		r.started = true
		p.offload = true
		p.prepareStep(r)
		if wall < 20*time.Millisecond || !vm.PendingBlock.WallSince.After(since) {
			t.Fatalf("wall=%v; WallSince not advanced", wall)
		}
		if vm.Host.Offload != nil {
			t.Fatal("offload must not be armed while waiting on a block")
		}

		// With a CPU meter the wall clock is not charged.
		wall = 0
		vm.CPU = &CPUMeter{}
		p.prepareStep(r)
		if wall != 0 {
			t.Fatalf("wall=%v, want 0 under CPU meter", wall)
		}
	})

	t.Run("check_time_stops_and_abandons", func(t *testing.T) {
		calls := 0
		vm := &VM{PendingBlock: &PendingBlock{}, CheckTimeFn: func(v *VM) error {
			calls++
			v.Fatal = &Diagnostic{Kind: DiagnosticTimeout, Message: "late"}
			return v.Fatal
		}}
		p, r := newTestProgram(vm)
		if !p.prepareStep(r) || calls != 1 || vm.PendingBlock != nil || vm.Host.AbandonedBlocks != 1 || r.started {
			t.Fatal("CheckTimeFn error must stop and abandon the block before starting")
		}
	})
}

func TestRunLevelHooks(t *testing.T) {
	t.Run("drive_finish_and_check_time", func(t *testing.T) {
		var c hookCounts
		finishes := 0
		rt := NewRuntime(RuntimeSetup{})
		rt.StartFn = func(_ *Runtime, code Code, entryProto int, _ *ProgramOptions) (*Running, *Outcome) {
			vm := hookedVM(&c)
			vm.GCPointFn = func(v *VM) { c.gcPoint++; v.GCPending = false }
			steps := 0
			vm.ContinueFramesFn = func(v *VM) {
				steps++
				if steps == 2 {
					v.Outcome = &Outcome{Value: "raw"}
				}
			}
			vm.DriveFn = func(v *VM) {
				c.drive++
				if c.drive == 1 {
					v.Host.Tasks.Enqueue(TaskResult{PromiseID: 1})
				}
			}
			vm.FinishFn = func(v *VM, src string) Outcome {
				finishes++
				return Outcome{Value: v.Outcome.Value.(string) + ":" + src}
			}
			return NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
		}
		out, err := NewProgram(rt, Code{Source: "src"}, nil).Run()
		if err != nil || out.Value != "raw:src" || finishes != 1 {
			t.Fatalf("Run() = %+v, %v; finishes=%d", out, err, finishes)
		}
		if c != (hookCounts{drive: 2, gcPoint: 1, gcIdle: 1, heapPoint: 1, heapWait: 1}) {
			t.Fatalf("hook counts = %+v", c)
		}

		// CheckTimeFn failing on entry ends the run with its fatal before main runs.
		rt.StartFn = func(_ *Runtime, code Code, entryProto int, _ *ProgramOptions) (*Running, *Outcome) {
			vm := &VM{
				CallMainFn: func(*VM, int) { t.Error("main must not run after a time failure") },
				CheckTimeFn: func(v *VM) error {
					v.Fatal = &Diagnostic{Kind: DiagnosticTimeout, Message: "custom timeout"}
					return v.Fatal
				},
			}
			return NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
		}
		out, err = NewProgram(rt, Code{Source: "src"}, nil).Run()
		if err != nil || out.Err == nil || out.Err.Message != "custom timeout" {
			t.Fatalf("Run() = %+v, %v; want custom timeout", out, err)
		}
	})

	t.Run("budget_used_feeds_capture", func(t *testing.T) {
		vm := &VM{Suspended: true, SuspendWanted: true, BudgetUsedFn: func(*VM) (time.Duration, Carried) {
			return 5 * time.Millisecond, Carried{WaitElapsed: time.Millisecond, SliceUsed: 2 * time.Millisecond}
		}}
		launched := false
		vm.Host.Queued = []func(*VM){func(*VM) { launched = true }}
		r := New(vm, "bud", true)
		p := newProgramWithState(NewRuntime(RuntimeSetup{}), stateRunning, r, nil)
		var got CaptureParams
		p.rt.CaptureFn = func(_ *VM, params CaptureParams) (Snapshot, *Refusal) {
			got = params
			return Snapshot{}, &Refusal{Kind: RefusalOther}
		}
		r.ActiveBefore = 9 * time.Millisecond
		if p.checkpoint() != nil || vm.Suspended || vm.SuspendWanted || !launched {
			t.Fatal("checkpoint must clear the stop and launch queued calls")
		}
		want := CaptureParams{Code: "bud", TypeScript: true, Active: 9 * time.Millisecond,
			Carried: Carried{WaitElapsed: time.Millisecond, SliceUsed: 2 * time.Millisecond}}
		if got != want {
			t.Fatalf("capture params = %+v, want %+v", got, want)
		}
		r.ActiveBefore = time.Millisecond
		p.checkpoint()
		if got.Active != 5*time.Millisecond {
			t.Fatalf("Active = %v, want 5ms", got.Active)
		}

		// checkpoint and detach are no-ops once the run has ended.
		p.state = stateDone
		if p.checkpoint() != nil {
			t.Fatal("checkpoint on a finished program must return nil")
		}
		vm.Host.Calls = []*HostCall{{ID: 1}}
		p.detach()
		if vm.Host.Calls == nil || vm.Host.Suspending.Load() {
			t.Fatal("detach on a finished program must not touch the VM")
		}
	})

	t.Run("outcome_fn_and_vm_outcome", func(t *testing.T) {
		vm := &VM{OutcomeFn: func(_ *VM, src string) Outcome { return Outcome{Value: "custom:" + src} }}
		if out := vmOutcome(vm, "x"); out.Value != "custom:x" {
			t.Fatalf("OutcomeFn outcome = %+v", out)
		}
		if out := finishRunning(New(vm, "y", false)); out.Value != "custom:y" {
			t.Fatalf("finishRunning without FinishFn = %+v", out)
		}
		plain := &VM{Fatal: &Diagnostic{Kind: DiagnosticTimeout, Message: "t"}, Outcome: &Outcome{Value: "v"}}
		plain.Host.MetadataFn = func() any { return "m" }
		out := vmOutcome(plain, "")
		if out.Err == nil || out.Err == plain.Fatal || out.Err.Message != "t" || out.Metadata != "m" {
			t.Fatalf("fatal outcome = %+v", out)
		}
		plain.Fatal = nil
		if out := vmOutcome(plain, ""); out.Value != "v" {
			t.Fatalf("explicit outcome = %+v", out)
		}
		plain.Outcome = nil
		if out := vmOutcome(plain, ""); out.Value != nil || out.Err != nil || out.Metadata != "m" {
			t.Fatalf("default outcome = %+v", out)
		}
	})

	t.Run("session_uses_step_and_outcome_hooks", func(t *testing.T) {
		stepStarts := 0
		rt := NewRuntime(RuntimeSetup{})
		rt.StartFn = func(_ *Runtime, code Code, entryProto int, _ *ProgramOptions) (*Running, *Outcome) {
			vm := &VM{
				CPU:         &CPUMeter{Active: time.Hour},
				StartStepFn: func(*VM) { stepStarts++ },
				OutcomeFn:   func(v *VM, src string) Outcome { return Outcome{Value: "sess:" + src} },
				ContinueFramesFn: func(v *VM) {
					v.Outcome = &Outcome{}
				},
			}
			return NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
		}
		sess := NewSession(rt, Code{Source: "s"}, nil)
		wall := time.Second
		sess.running.VM.Slice = &SliceTracker{Wall: &wall}
		sess.running.Carried = Carried{SliceUsed: time.Second}
		out := sess.DriveSession(nil)
		vm := sess.SessionVM()
		if out.Value != "sess:s" || stepStarts != 1 || vm.Slice != nil || vm.CPU.Active != 0 || sess.running.Carried != (Carried{}) {
			t.Fatalf("out=%+v stepStarts=%d slice=%v cpu=%v", out, stepStarts, vm.Slice, vm.CPU.Active)
		}
	})
}

func TestResumeAndRestoreSessionErrors(t *testing.T) {
	rt := NewRuntime(RuntimeSetup{})
	for name, fn := range map[string]func(*Runtime, *Snapshot) (*Program, error){
		"resume":          Resume,
		"restore_session": RestoreSession,
	} {
		t.Run(name, func(t *testing.T) {
			var se *SnapshotError
			if _, err := fn(rt, nil); !errors.As(err, &se) || se.Error() != "snapshot is nil" {
				t.Fatalf("nil snapshot: err = %v", err)
			}
			startErr := errors.New("start failed")
			rt.StartForResumeFn = func(*Runtime, SnapshotHeader) (*Running, error) { return nil, startErr }
			if _, err := fn(rt, &Snapshot{}); !errors.Is(err, startErr) {
				t.Fatalf("StartForResumeFn error: err = %v", err)
			}
			rt.StartForResumeFn = nil
			restoreErr := errors.New("restore failed")
			rt.RestoreFn = func(*VM, *Snapshot) error { return restoreErr }
			if _, err := fn(rt, &Snapshot{}); !errors.Is(err, restoreErr) {
				t.Fatalf("RestoreFn error: err = %v", err)
			}
			rt.RestoreFn = nil
		})
	}

	t.Run("default_restore", func(t *testing.T) {
		header := SnapshotHeader{Code: "c", TypeScript: true, Active: time.Second, Carried: Carried{SliceUsed: 2}}
		p, err := Resume(nil, &Snapshot{Header: header})
		if err != nil {
			t.Fatalf("Resume() error = %v", err)
		}
		r := p.running
		if r.Code != "c" || !r.TypeScript || r.ActiveBefore != time.Second || r.Carried != header.Carried ||
			!r.resumed() || r.VM.Session != nil || p.session || r.VM.Host.Shared != p.shared {
			t.Fatalf("unexpected resumed run: %+v", r)
		}
		header.IsSession = true
		sp, err := RestoreSession(nil, &Snapshot{Header: header})
		if err != nil || !sp.session || sp.SessionVM() == nil || sp.SessionVM().Session == nil {
			t.Fatalf("RestoreSession() = %+v, %v", sp, err)
		}
	})

	t.Run("rebudget_and_restore_hooks", func(t *testing.T) {
		rebudgets, restores := 0, 0
		rt := NewRuntime(RuntimeSetup{})
		rt.StartForResumeFn = func(_ *Runtime, h SnapshotHeader) (*Running, error) {
			return New(&VM{RebudgetFn: func(*VM) { rebudgets++ }}, h.Code, h.TypeScript), nil
		}
		rt.RestoreFn = func(vm *VM, s *Snapshot) error {
			restores++
			vm.HeapLen = len(s.Data)
			return nil
		}
		p, err := Resume(rt, &Snapshot{Header: SnapshotHeader{Code: "k"}, Data: []byte("1234")})
		if err != nil || rebudgets != 1 || restores != 1 || p.running.VM.HeapLen != 4 {
			t.Fatalf("Resume() err=%v rebudgets=%d restores=%d", err, rebudgets, restores)
		}
	})
}

func TestRunWrappersReturnInterrupted(t *testing.T) {
	rt := NewRuntime(RuntimeSetup{})
	rt.StartFn = func(_ *Runtime, code Code, entryProto int, _ *ProgramOptions) (*Running, *Outcome) {
		vm := &VM{CallMainFn: func(v *VM, _ int) {
			v.Host.Tasks.Enqueue(TaskResult{PromiseID: 1, Settlement: Settlement{Kind: SettlementInterrupted}})
		}}
		return NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
	}
	p := NewProgram(rt, Code{Source: "i()"}, nil)
	out, err := p.Run()
	if !errors.Is(err, ErrInterrupted) || out.Err != nil || out.Value != nil {
		t.Fatalf("Run() = %+v, %v; want ErrInterrupted", out, err)
	}
	if fin := p.shared.finished; fin == nil || fin.Outcome.Err.Message != "The run was interrupted." {
		t.Fatalf("finished = %+v", fin)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p2 := NewProgram(rt, Code{Source: "i()"}, nil)
	susp := p2.Suspender()
	out, err = p2.RunAsync(ctx)
	if !errors.Is(err, ErrInterrupted) || out.Err != nil {
		t.Fatalf("RunAsync() = %+v, %v; want ErrInterrupted", out, err)
	}
	if res, err := susp.Suspend(nil); err != nil || !res.IsDone() || res.Outcome.Err.Message != "The run was interrupted." {
		t.Fatalf("Suspend() after interrupt = %+v, %v", res, err)
	}
	if p2.state != stateDone || p2.running != nil {
		t.Fatal("cancelled program must be closed")
	}
}

func TestSessionEdgeCases(t *testing.T) {
	failing := NewRuntime(RuntimeSetup{})
	failing.StartFn = func(*Runtime, Code, int, *ProgramOptions) (*Running, *Outcome) {
		return nil, &Outcome{Err: &Diagnostic{Kind: DiagnosticCompileError, Message: "bad"}}
	}

	t.Run("compile_failure", func(t *testing.T) {
		sess := NewLiveSession(failing, Code{Source: "("}, nil)
		if sess.SessionVM() != nil || !sess.session {
			t.Fatal("failed session must have no VM")
		}
		if out := sess.DriveSession(func(*VM) { t.Error("start must not run") }); out.Err == nil || out.Err.Message != "bad" {
			t.Fatalf("DriveSession() = %+v", out)
		}
		if _, err := sess.SaveSession(); err == nil || err.Error() != "The session failed to compile, so it can't be saved." {
			t.Fatalf("SaveSession() err = %v", err)
		}
	})

	newSession := func() *Program {
		rt := NewRuntime(RuntimeSetup{})
		rt.StartFn = func(_ *Runtime, code Code, entryProto int, _ *ProgramOptions) (*Running, *Outcome) {
			vm := &VM{ContinueFramesFn: func(v *VM) {
				if v.Host.Shared.Requested() {
					v.Suspended = true
				}
			}}
			return NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
		}
		return NewSession(rt, Code{Source: "s"}, nil)
	}

	t.Run("guarded_normal_return", func(t *testing.T) {
		sess := newSession()
		out := sess.DriveSessionGuarded(func(v *VM) { v.Outcome = &Outcome{Value: "fine"} })
		if out.Value != "fine" || out.Err != nil || sess.SessionVM().Fatal != nil {
			t.Fatalf("DriveSessionGuarded() = %+v", out)
		}
	})

	t.Run("guarded_closed_session_panics_without_vm", func(t *testing.T) {
		sess := newSession()
		sess.Close()
		out := sess.DriveSessionGuarded(nil)
		if out.Err == nil || out.Err.Message != "The host panicked during a session call." || out.Metadata != nil {
			t.Fatalf("DriveSessionGuarded() on closed session = %+v", out)
		}
	})

	t.Run("save_blockers_and_refusal", func(t *testing.T) {
		sess := newSession()
		vm := sess.SessionVM()
		vm.Host.SuspendBlockersFn = func(*VM) SuspendBlockers { return SuspendBlockers{Guards: []string{"lock"}} }
		if _, err := sess.SaveSession(); err == nil || !strings.Contains(err.Error(), "active resource: lock") {
			t.Fatalf("SaveSession() with blockers err = %v", err)
		}
		vm.Host.SuspendBlockersFn = nil
		sess.rt.CaptureFn = func(*VM, CaptureParams) (Snapshot, *Refusal) {
			return Snapshot{}, &Refusal{Kind: RefusalOther, Message: "opaque"}
		}
		if _, err := sess.SaveSession(); err == nil || err.Error() != "The run's state couldn't be saved: opaque" {
			t.Fatalf("SaveSession() with refusal err = %v", err)
		}
	})

	t.Run("suspended_session_call_reports_vm_outcome", func(t *testing.T) {
		sess := newSession()
		vm := sess.SessionVM()
		vm.Host.MetadataFn = func() any { return "md" }
		susp := sess.Suspender()
		suspCh := make(chan RunOutcome, 1)
		go func() {
			res, _ := susp.Suspend(nil)
			suspCh <- res
		}()
		waitUntil(t, sess.shared.Requested)
		out := sess.DriveSession(nil)
		if out.Metadata != "md" || out.Err != nil || !vm.Resumed {
			t.Fatalf("DriveSession() suspended = %+v", out)
		}
		if res := <-suspCh; !res.IsSuspended() || !res.Suspended.State.Header.IsSession {
			t.Fatalf("Suspend() = %+v", res)
		}
	})
}

func TestSharedEdgeCases(t *testing.T) {
	t.Run("zero_value_lazy_cond", func(t *testing.T) {
		s := &Shared{}
		s.answer(RunOutcome{}, nil)
		if s.cond == nil {
			t.Fatal("answer must lazily init cond")
		}
		s2 := &Shared{}
		s2.EnterSync("k", "p")
		if s2.cond == nil {
			t.Fatal("EnterSync must lazily init cond")
		}
		s3 := &Shared{}
		s3.finish(DoneOutcome(Outcome{Value: "done"}))
		if res, err := (Suspender{shared: s3}).Suspend(nil); err != nil || res.Outcome.Value != "done" || s3.cond == nil {
			t.Fatalf("Suspend() on finished zero-value Shared = %+v, %v", res, err)
		}
	})

	t.Run("leave_sync_and_waker_unwatched", func(t *testing.T) {
		s := NewShared()
		s.EnterSync("k", "p")
		s.LeaveSync()
		s.setWaker(func() {})
		if s.syncCall == nil || s.wakeFn != nil {
			t.Fatal("unwatched LeaveSync/setWaker must be no-ops")
		}
		s.watched.Store(true)
		s.LeaveSync()
		s.setWaker(func() {})
		if s.syncCall != nil || s.wakeFn == nil {
			t.Fatal("watched LeaveSync/setWaker must update state")
		}
	})

	t.Run("finish_resolves_blocked_suspend", func(t *testing.T) {
		s := &Shared{}
		woke := make(chan struct{}, 1)
		s.watched.Store(true)
		s.setWaker(func() { woke <- struct{}{} })
		resCh := make(chan RunOutcome, 1)
		go func() {
			res, err := (Suspender{shared: s}).Suspend(new(5))
			if err != nil {
				t.Errorf("Suspend() error = %v", err)
			}
			resCh <- res
		}()
		<-woke
		waitUntil(t, s.Requested)
		s.finish(DoneOutcome(Outcome{Value: "fin"}))
		if res := <-resCh; !res.IsDone() || res.Outcome.Value != "fin" {
			t.Fatalf("Suspend() = %+v, want finished outcome", res)
		}
		if s.Requested() || s.hasRequest || s.requestMaxBytes != nil {
			t.Fatal("finish must clear the pending request")
		}
	})

	t.Run("finish_after_request_taken", func(t *testing.T) {
		s := NewShared()
		resCh := make(chan RunOutcome, 1)
		go func() {
			res, _ := (Suspender{shared: s}).Suspend(nil)
			resCh <- res
		}()
		waitUntil(t, s.Requested)
		if has, max := s.takeRequest(); !has || max != nil {
			t.Fatal("expected a pending request")
		}
		if has, _ := s.takeRequest(); has {
			t.Fatal("request must be taken only once")
		}
		s.finish(DoneOutcome(Outcome{Value: "late"}))
		if res := <-resCh; res.Outcome.Value != "late" {
			t.Fatalf("Suspend() = %+v, want finished outcome", res)
		}
	})
}

func TestTimersAndTimeouts(t *testing.T) {
	t.Run("single_timer_replaced", func(t *testing.T) {
		p, _ := newTestProgram(&VM{})
		p.scheduleWake(time.Hour)
		first := p.timer
		p.scheduleWake(time.Hour)
		if p.timer == nil || p.timer == first {
			t.Fatal("expected a fresh timer")
		}
		if first.Stop() {
			t.Fatal("previous timer must already be stopped")
		}
		p.stopTimers()
		if p.timer != nil {
			t.Fatal("stopTimers must clear the timer")
		}
		p.stopTimers()

		// A zero-delay wake signals the driver.
		p.scheduleWake(0)
		select {
		case <-p.wakeCh:
		case <-time.After(5 * time.Second):
			t.Fatal("expected timer to signal wake")
		}
		p.stopTimers()
	})

	t.Run("arm_timeout", func(t *testing.T) {
		p, r := newTestProgram(&VM{})
		p.armTimeout(r)
		if p.timer != nil {
			t.Fatal("no timeout configured must not arm a timer")
		}
		r.VM.Limits.TimeoutMS = u64Ptr(3_600_000)
		r.VM.Start = time.Now()
		p.armTimeout(r)
		first := p.timer
		if first == nil || !r.timerArmed {
			t.Fatal("expected wall-clock timer to be armed")
		}
		p.armTimeout(r)
		if p.timer != first {
			t.Fatal("wall-clock timer must only arm once")
		}

		r.VM.CPU = &CPUMeter{Active: time.Minute}
		p.armTimeout(r)
		armed := r.VM.CPU.Armed
		if armed == nil || p.timer == first || time.Until(*armed) < 58*time.Minute {
			t.Fatalf("expected CPU timer armed ~59m out, got %v", armed)
		}
		cpuTimer := p.timer
		p.armTimeout(r)
		if p.timer != cpuTimer || r.VM.CPU.Armed != armed {
			t.Fatal("future CPU arm must not re-arm")
		}
		past := time.Now().Add(-time.Second)
		r.VM.CPU.Armed = &past
		p.armTimeout(r)
		if p.timer == cpuTimer || r.VM.CPU.Armed == &past {
			t.Fatal("expired CPU arm must re-arm")
		}
		p.stopTimers()
	})

	t.Run("poll_pending_block", func(t *testing.T) {
		p, r := newTestProgram(&VM{})
		if handled, _ := p.pollPendingBlock(r); handled {
			t.Fatal("no block must not be handled")
		}
		r.VM.PendingBlock = &PendingBlock{}
		if handled, pending := p.pollPendingBlock(r); !handled || !pending || r.VM.Host.Tasks.ParentWaker() == nil {
			t.Fatal("nil Poll must park")
		}
		ready := false
		wantErr := errors.New("e")
		r.VM.PendingBlock.Poll = func() (bool, any, error) { return ready, "v", wantErr }
		r.VM.Host.Tasks.Enqueue(TaskResult{})
		<-p.wakeCh
		if handled, pending := p.pollPendingBlock(r); !handled || pending {
			t.Fatal("unready poll with ready tasks must not park")
		}
		r.VM.Host.Tasks.PollReady()
		if handled, pending := p.pollPendingBlock(r); !handled || !pending {
			t.Fatal("unready poll without tasks must park")
		}
		ready = true
		r.VM.Suspended = true
		handled, pending := p.pollPendingBlock(r)
		pb := r.VM.PendingBlock
		if !handled || pending || r.VM.Suspended || !pb.HasResult || pb.Result != "v" || pb.Err != wantErr {
			t.Fatalf("ready poll: pb=%+v", pb)
		}
	})
}

func TestTypesHelpers(t *testing.T) {
	if (Diagnostic{Message: "boom"}).Error() != "boom" {
		t.Fatal("Diagnostic.Error()")
	}
	if (&SuspendError{Message: "m"}).Error() != "m" {
		t.Fatal("SuspendError.Error()")
	}

	c := &CPUMeter{Active: 3 * time.Millisecond}
	if got := c.RemainingWait(10 * time.Millisecond); got != 7*time.Millisecond {
		t.Fatalf("RemainingWait = %v, want 7ms", got)
	}
	c.Active = 20 * time.Millisecond
	if got := c.RemainingWait(10 * time.Millisecond); got != 0 {
		t.Fatalf("RemainingWait = %v, want 0", got)
	}
	c.Active = 10 * time.Millisecond
	if got := c.RemainingWait(10 * time.Millisecond); got != 0 {
		t.Fatalf("RemainingWait at limit = %v, want 0", got)
	}

	var q TaskQueue
	if q.ParentWaker() != nil {
		t.Fatal("ParentWaker must start nil")
	}
	q.SetParent(func() {})
	if q.ParentWaker() == nil {
		t.Fatal("ParentWaker must return the parent")
	}

	var h Host
	if h.Key(5) != "run:5" {
		t.Fatalf("Key = %q", h.Key(5))
	}
	h.RunID = "abc"
	if h.Key(6) != "abc:6" {
		t.Fatalf("Key = %q", h.Key(6))
	}
	h.Calls = []*HostCall{{ID: 1}, {ID: 2}}
	h.Settled(99)
	h.Settled(1)
	if len(h.Calls) != 1 || h.Calls[0].ID != 2 || h.Metadata() != nil {
		t.Fatalf("Settled/Metadata: calls=%v", h.Calls)
	}

	var nilRT *Runtime
	if s := nilRT.Setup(); s.CompileStackBytes != DefaultCompileStackBytes || s.Offload {
		t.Fatalf("nil Setup() = %+v", s)
	}
	if s := (&Runtime{}).Setup(); s.CompileStackBytes != DefaultCompileStackBytes {
		t.Fatalf("zero Setup() = %+v", s)
	}
	if s := NewRuntime(RuntimeSetup{Offload: true}).Setup(); !s.Offload || s.CompileStackBytes != DefaultCompileStackBytes {
		t.Fatalf("NewRuntime Setup() = %+v", s)
	}

	r, failed := nilRT.startProgram(Code{Source: "a", TypeScript: true}, 2, &ProgramOptions{TimeoutMS: 250})
	if failed != nil || r.Code != "a" || !r.TypeScript || r.EntryProto != 2 || r.VM.Limits.TimeoutMS == nil || *r.VM.Limits.TimeoutMS != 250 {
		t.Fatalf("default startProgram = %+v", r)
	}
	if r, _ := nilRT.startProgram(Code{}, 0, &ProgramOptions{}); r.VM.Limits.TimeoutMS != nil {
		t.Fatal("zero TimeoutMS must leave no limit")
	}
	if r, _ := nilRT.startProgram(Code{}, 0, nil); r.VM.Limits.TimeoutMS != nil {
		t.Fatal("nil options must leave no limit")
	}
	if p := NewProgram(nil, Code{Source: "t"}, &ProgramOptions{TimeoutMS: 1}); p.running.VM.Limits.TimeoutMS == nil {
		t.Fatal("NewProgram with default runtime must apply TimeoutMS")
	}

	rt := NewRuntime(RuntimeSetup{})
	rt.CaptureFn = func(_ *VM, params CaptureParams) (Snapshot, *Refusal) {
		return Snapshot{Data: []byte("custom:" + params.Code)}, nil
	}
	if snap, refusal := rt.captureSnapshot(&VM{}, CaptureParams{Code: "z"}); refusal != nil || string(snap.Data) != "custom:z" {
		t.Fatalf("custom CaptureFn snapshot = %+v", snap)
	}
	snap, _ := nilRT.captureSnapshot(&VM{Session: &SessionState{}}, CaptureParams{Code: "q", Active: 1})
	if !snap.Header.IsSession || snap.Header.Code != "q" || snap.Header.Active != 1 || string(snap.Data) != "q" {
		t.Fatalf("default snapshot = %+v", snap)
	}
	data := []byte("xyz")
	decoded, err := nilRT.snapshotFromBytes(data, snap.Header)
	data[0] = 'X'
	if err != nil || string(decoded.Data) != "xyz" || decoded.Header != snap.Header {
		t.Fatalf("default snapshotFromBytes = %+v, %v", decoded, err)
	}

	vm := &VM{}
	if used, carried := vm.BudgetUsed(); used != 0 || carried != (Carried{}) {
		t.Fatal("BudgetUsed with zero Start must be zero")
	}
	vm.Start = time.Now().Add(-time.Second)
	if used, _ := vm.BudgetUsed(); used < time.Second {
		t.Fatalf("BudgetUsed = %v, want >= 1s", used)
	}
	vm.Limits.TimeoutMS = u64Ptr(1)
	if err := vm.CheckTime(); err == nil || vm.Fatal.Kind != DiagnosticTimeout {
		t.Fatalf("CheckTime() = %v, want timeout", err)
	}

	t.Run("run_compute_stretch_with_cpu_meter", func(t *testing.T) {
		inFlight := false
		driven := 0
		vm := &VM{CPU: &CPUMeter{}}
		vm.ContinueFramesFn = func(v *VM) { inFlight = v.CPU.InFlight && v.CooperativeBlock }
		vm.DriveFn = func(*VM) { driven++ }
		runComputeStretch(New(vm, "", false))
		if !inFlight || vm.CPU.InFlight || vm.CooperativeBlock || driven != 1 {
			t.Fatalf("inFlight=%v after=%v coop=%v driven=%d", inFlight, vm.CPU.InFlight, vm.CooperativeBlock, driven)
		}
		vm.Suspended = true
		runComputeStretch(New(vm, "", false))
		vm.Suspended = false
		vm.PendingBlock = &PendingBlock{}
		runComputeStretch(New(vm, "", false))
		if driven != 1 {
			t.Fatalf("driven=%d; suspended or blocked stretches must not drive", driven)
		}
	})

	t.Run("round_trip_env_default", func(t *testing.T) {
		p, _ := newTestProgram(&VM{})
		if got, want := p.roundTripsEnabled(p.running.VM), os.Getenv("ISOJS_ROUNDTRIP") == "1"; got != want {
			t.Fatalf("roundTripsEnabled() = %v, want %v", got, want)
		}
		p.Suspender()
		p.roundTripOverride = new(true)
		if p.roundTripsEnabled(p.running.VM) {
			t.Fatal("watched programs must not round trip")
		}
	})
}

func TestProgramDriverEdgeBranches(t *testing.T) {
	t.Run("step_and_checkpoint_when_done", func(t *testing.T) {
		// A finished program has no running VM: step parks and checkpoint is a no-op.
		p, _ := newTestProgram(&VM{})
		p.state, p.running = stateDone, nil
		done, out, err := p.step(context.Background())
		if done || out != (RunOutcome{}) || err != nil {
			t.Fatalf("step() = %v, %+v, %v; want false, zero, nil", done, out, err)
		}
		if got := p.checkpoint(); got != nil {
			t.Fatalf("checkpoint() = %+v, want nil", got)
		}

		// A running state without a Running is treated the same way.
		p.state = stateRunning
		if done, out, err := p.step(context.Background()); done || out != (RunOutcome{}) || err != nil {
			t.Fatalf("step() with nil running = %v, %+v, %v; want false, zero, nil", done, out, err)
		}
		if got := p.checkpoint(); got != nil {
			t.Fatalf("checkpoint() with nil running = %+v, want nil", got)
		}
	})

	t.Run("park_for_wake_with_pending_request", func(t *testing.T) {
		// A pending request short-circuits parking before any timeout is armed.
		vm := &VM{}
		vm.Limits.TimeoutMS = u64Ptr(1000)
		p, r := newTestProgram(vm)
		p.shared.requested.Store(true)
		if !p.parkForWake(r) {
			t.Fatal("parkForWake() = false, want true with a pending request")
		}
		if r.timerArmed {
			t.Fatal("parkForWake() must not arm a timeout when a request is pending")
		}
	})

	t.Run("step_retries_and_suspends", func(t *testing.T) {
		// The first pass idles into parkForWake, which sees the pending request and
		// retries; the second pass stops at a safe point and answers the suspension.
		calls := 0
		vm := &VM{ContinueFramesFn: func(v *VM) {
			calls++
			if calls > 1 {
				v.Suspended = true
			}
		}}
		p, _ := newTestProgram(vm)
		p.shared.mu.Lock()
		p.shared.hasRequest = true
		p.shared.requested.Store(true)
		p.shared.mu.Unlock()

		done, out, err := p.step(context.Background())
		if err != nil || !done || !out.IsSuspended() {
			t.Fatalf("step() = %v, %+v, %v; want suspended", done, out, err)
		}
		if calls != 2 {
			t.Fatalf("ContinueFrames calls = %d, want 2", calls)
		}
		if p.state != stateDone || p.running != nil || p.shared.Requested() {
			t.Fatalf("after suspend: state=%v running=%v requested=%v", p.state, p.running, p.shared.Requested())
		}
		if p.shared.finished == nil || !p.shared.finished.IsSuspended() {
			t.Fatal("expected shared outcome to record the suspension")
		}
	})
}

func TestArmTimeoutZeroStartUsesActiveBefore(t *testing.T) {
	// A freshly restored VM with a zero Start time must derive its deadline from
	// ActiveBefore rather than treating zero time as an already-expired deadline.
	rt := NewRuntime(RuntimeSetup{})
	timeout := uint64(150)

	// When ActiveBefore is zero, the timer must not fire immediately.
	vm1 := &VM{Limits: Limits{TimeoutMS: &timeout}}
	r1 := New(vm1, "a", false)
	p1 := newProgramWithState(rt, stateRunning, r1, nil)
	defer p1.Close()

	p1.armTimeout(r1)
	select {
	case <-p1.wakeCh:
		t.Fatal("armTimeout fired immediately for zero VM.Start with remaining budget")
	case <-time.After(30 * time.Millisecond):
	}

	// When ActiveBefore already meets the timeout, the timer wakes promptly.
	vm2 := &VM{Limits: Limits{TimeoutMS: &timeout}}
	r2 := New(vm2, "b", false)
	r2.ActiveBefore = 200 * time.Millisecond
	p2 := newProgramWithState(rt, stateRunning, r2, nil)
	defer p2.Close()

	p2.armTimeout(r2)
	select {
	case <-p2.wakeCh:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("armTimeout did not wake promptly when ActiveBefore exceeded TimeoutMS")
	}
}
