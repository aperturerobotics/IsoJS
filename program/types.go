// Package program manages a single execution of a Isojs program,
// supporting synchronous runs, context-aware asynchronous runs, cooperative
// suspension and resumption, session-scoped multi-call runs, and worker
// offloading for long compute stretches.
package program

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// DefaultCompileStackBytes is the default native stack budget allocated for
	// compiling a module in place.
	DefaultCompileStackBytes = 8 * 1024 * 1024

	// DefaultRunStackBudget is the default call stack budget for a program run.
	DefaultRunStackBudget = 1024

	// OffloadAfter is the continuous compute threshold after which an async run
	// moves execution to a background worker goroutine.
	OffloadAfter = time.Millisecond

	// RoundTripTicks is the initial back-edge interval for round-trip testing mode.
	RoundTripTicks uint32 = 64

	// RoundTripMax is the maximum back-edge interval for round-trip testing mode.
	RoundTripMax uint32 = 1 << 16

	// roundTripHeapDivisor scales the heap-delta contribution to round-trip skip counts.
	roundTripHeapDivisor = 800

	// roundTripBytesDivisor scales the snapshot-size contribution to round-trip skip counts.
	roundTripBytesDivisor = 400_000
)

// ErrInterrupted is returned when a host call interrupts a running program.
var ErrInterrupted = errors.New("program run interrupted")

// DiagnosticKind categorizes a fatal or returned execution diagnostic.
type DiagnosticKind int

const (
	// DiagnosticExecutionFailure indicates an execution or host failure.
	DiagnosticExecutionFailure DiagnosticKind = iota
	// DiagnosticMemoryLimitExceeded indicates the run exceeded its heap limit.
	DiagnosticMemoryLimitExceeded
	// DiagnosticTimeout indicates the run exceeded its time budget.
	DiagnosticTimeout
	// DiagnosticCompileError indicates the program failed to compile.
	DiagnosticCompileError
)

// Diagnostic describes an error produced during compilation or execution.
type Diagnostic struct {
	Kind    DiagnosticKind
	Message string
}

// Error implements the error interface.
func (d Diagnostic) Error() string {
	return d.Message
}

// Outcome represents the completed result of a program or session call.
type Outcome struct {
	Value     any
	Err       *Diagnostic
	Warnings  []string
	Logs      []string
	Truncated bool
	Metadata  any
}

// RunOutcomeKind distinguishes between a completed run and a suspended run.
type RunOutcomeKind int

const (
	// RunOutcomeDone indicates the run finished with an Outcome.
	RunOutcomeDone RunOutcomeKind = iota
	// RunOutcomeSuspended indicates the run was suspended with a saved Snapshot.
	RunOutcomeSuspended
)

// RunOutcome describes how a run ended: either completed with an Outcome or
// suspended with its saved state.
type RunOutcome struct {
	Kind      RunOutcomeKind
	Outcome   *Outcome
	Suspended *Suspended
}

// DoneOutcome constructs a RunOutcome representing a completed run.
func DoneOutcome(outcome Outcome) RunOutcome {
	copyOutcome := outcome
	return RunOutcome{
		Kind:    RunOutcomeDone,
		Outcome: &copyOutcome,
	}
}

// SuspendedOutcome constructs a RunOutcome representing a suspended run.
func SuspendedOutcome(suspended Suspended) RunOutcome {
	copySuspended := suspended
	return RunOutcome{
		Kind:      RunOutcomeSuspended,
		Suspended: &copySuspended,
	}
}

// IsDone reports whether the run finished with an Outcome.
func (r RunOutcome) IsDone() bool {
	return r.Kind == RunOutcomeDone
}

// IsSuspended reports whether the run ended by suspending.
func (r RunOutcome) IsSuspended() bool {
	return r.Kind == RunOutcomeSuspended
}

// Suspended holds the serialized state of a suspended run, which Resume can
// continue in the same or another compatible process.
type Suspended struct {
	State Snapshot
}

// RunningCall identifies an active host call that prevents a run from suspending.
type RunningCall struct {
	// Key is the call's unique key in "<runId>:<callId>" format.
	Key string
	// Path is how the program names the function (e.g., "fetch", "fs.readFile").
	Path string
}

// SuspendError explains why a suspend or session-save request was refused.
// When a suspend fails, the underlying run continues untouched.
type SuspendError struct {
	Message string
	Running []RunningCall
}

// Error implements the error interface.
func (e *SuspendError) Error() string {
	return e.Message
}

func newRunningSuspendError(running []RunningCall) *SuspendError {
	// Format active call paths with singular/plural grammar.
	paths := make([]string, len(running))
	for i, call := range running {
		paths[i] = call.Path
	}
	verb := "are"
	if len(paths) == 1 {
		verb = "is"
	}
	return &SuspendError{
		Message: fmt.Sprintf("The run can't be suspended while %s %s running.", strings.Join(paths, ", "), verb),
		Running: running,
	}
}

func newOtherSuspendError(message string) *SuspendError {
	return &SuspendError{
		Message: message,
	}
}

// SuspendWatch is the observation interface exposed by Shared to the host layer.
type SuspendWatch interface {
	Requested() bool
	Watched() bool
	EnterSync(key, path string)
	LeaveSync()
}

// Code represents source code to be compiled and executed by a Runtime.
type Code struct {
	Source     string
	TypeScript bool
}

// ProgramOptions configures per-program execution options.
type ProgramOptions struct {
	TimeoutMS int64
	MaxSteps  uint64
}

// RuntimeSetup holds configuration shared by all programs created on a Runtime.
type RuntimeSetup struct {
	Offload           bool
	CompileStackBytes int
}

// SnapshotHeader stores metadata extracted from a Snapshot before restoring a VM.
type SnapshotHeader struct {
	Code       string
	TypeScript bool
	Active     time.Duration
	Carried    Carried
	IsSession  bool
}

// Snapshot holds the captured, serializable state of a suspended run or session.
type Snapshot struct {
	Header SnapshotHeader
	Data   []byte
}

// SnapshotError indicates a snapshot could not be validated or restored.
type SnapshotError struct {
	Message string
}

// Error implements the error interface.
func (e *SnapshotError) Error() string {
	return e.Message
}

// NewSnapshotError constructs a SnapshotError with the given message.
func NewSnapshotError(message string) *SnapshotError {
	return &SnapshotError{Message: message}
}

// RefusalKind classifies why snapshot capture refused to save VM state.
type RefusalKind int

const (
	// RefusalRunning indicates un-suspendable host calls are currently active.
	RefusalRunning RefusalKind = iota
	// RefusalOther indicates a general serialization or state refusal.
	RefusalOther
)

// RefusalCall identifies a call ID and path reported by snapshot capture.
type RefusalCall struct {
	CallID uint64
	Path   string
}

// Refusal describes why snapshot capture could not save a VM's state.
type Refusal struct {
	Kind    RefusalKind
	Calls   []RefusalCall
	Message string
}

// CaptureParams holds the metadata passed to snapshot capture.
type CaptureParams struct {
	Code       string
	TypeScript bool
	Active     time.Duration
	Carried    Carried
}

// Carried stores carried timing budgets across suspend/resume boundaries.
type Carried struct {
	WaitElapsed time.Duration
	SliceUsed   time.Duration
}

// Limits configures execution time and resource bounds for a VM.
type Limits struct {
	TimeoutMS *uint64
}

// CPUMeter tracks thread/compute CPU usage and wait deadlines.
type CPUMeter struct {
	Armed    *time.Time
	Active   time.Duration
	Carried  Carried
	InFlight bool
	WaitLeft func(limit time.Duration) time.Duration
}

// Start initializes the CPU meter with carried active time from prior runs.
func (c *CPUMeter) Start(activeBefore time.Duration, carried Carried) {
	c.Active = activeBefore
	c.Carried = carried
}

// Enter marks the start of an active execution stretch.
func (c *CPUMeter) Enter() {
	c.InFlight = true
}

// Leave marks the end of an active execution stretch.
func (c *CPUMeter) Leave(pending bool) {
	c.InFlight = false
	_ = pending
}

// RemainingWait returns the remaining wall-clock wait duration before timeout.
func (c *CPUMeter) RemainingWait(limit time.Duration) time.Duration {
	// Delegate to a custom wait calculator or clamp the remaining budget at zero.
	if c.WaitLeft != nil {
		return c.WaitLeft(limit)
	}
	left := limit - c.Active
	if left < 0 {
		return 0
	}
	return left
}

// SliceTracker tracks wall-clock compute slice accounting.
type SliceTracker struct {
	Wall *time.Duration
}

// OffloadState tracks compute offload deadlines and triggers.
type OffloadState struct {
	At  *time.Time
	Due bool
}

// SettlementKind classifies how an asynchronous host task resolved.
type SettlementKind int

const (
	// SettlementResolved indicates the host task completed with a value.
	SettlementResolved SettlementKind = iota
	// SettlementRejected indicates the host task failed with an error.
	SettlementRejected
	// SettlementInterrupted indicates the host task requested run interruption.
	SettlementInterrupted
)

// Settlement represents the outcome of a completed asynchronous host task.
type Settlement struct {
	Kind  SettlementKind
	Value any
	Err   error
}

// TaskResult pairs a promise/task identifier with its Settlement.
type TaskResult struct {
	PromiseID  uint64
	Settlement Settlement
}

// TaskQueue coordinates asynchronous host tasks and wakeups for a VM.
type TaskQueue struct {
	mu     sync.Mutex
	ready  []TaskResult
	wakeFn func()
}

// Enqueue adds a completed host task result and wakes any waiting driver.
func (q *TaskQueue) Enqueue(result TaskResult) {
	// Append the result under lock and invoke any registered wake callback outside the lock.
	q.mu.Lock()
	q.ready = append(q.ready, result)
	wake := q.wakeFn
	q.mu.Unlock()
	if wake != nil {
		wake()
	}
}

// PollReady drains and returns all currently ready task results.
func (q *TaskQueue) PollReady() []TaskResult {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.ready) == 0 {
		return nil
	}
	out := q.ready
	q.ready = nil
	return out
}

// HasReady reports whether any settled task results are waiting to be polled.
func (q *TaskQueue) HasReady() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.ready) > 0
}

// SetParent sets the wake callback invoked when a task completes or a timer fires.
func (q *TaskQueue) SetParent(wake func()) {
	q.mu.Lock()
	q.wakeFn = wake
	q.mu.Unlock()
}

// ParentWaker returns the current wake callback, if any.
func (q *TaskQueue) ParentWaker() func() {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.wakeFn
}

// Clear removes all queued ready results and clears the wake callback.
func (q *TaskQueue) Clear() {
	q.mu.Lock()
	q.ready = nil
	q.wakeFn = nil
	q.mu.Unlock()
}

// HostCall represents an in-flight asynchronous or durable host call.
type HostCall struct {
	ID       uint64
	Path     string
	Detached atomic.Bool
}

// SuspendBlockers lists active resources that prevent suspending or saving a run.
type SuspendBlockers struct {
	Responses []string
	Guards    []string
}

// PendingBlock represents a cooperative synchronous host operation waiting to resolve.
type PendingBlock struct {
	WallSince time.Time
	Poll      func() (ready bool, result any, err error)
	HasResult bool
	Result    any
	Err       error
}

// Host holds host-bridge state attached to a VM.
type Host struct {
	RunID             string
	Shared            SuspendWatch
	Calls             []*HostCall
	Queued            []func(*VM)
	Tasks             TaskQueue
	Offload           *OffloadState
	Suspending        atomic.Bool
	Interrupted       bool
	MetadataFn        func() any
	SuspendBlockersFn func(*VM) SuspendBlockers
	RoundTripBlocker  bool
	AbandonedBlocks   int
}

// Key formats the "<runId>:<callId>" key for a host call.
func (h *Host) Key(callID uint64) string {
	runID := h.RunID
	if runID == "" {
		runID = "run"
	}
	return fmt.Sprintf("%s:%d", runID, callID)
}

// EnsureOffload returns the host's OffloadState, allocating it if needed.
func (h *Host) EnsureOffload() *OffloadState {
	if h.Offload == nil {
		h.Offload = &OffloadState{}
	}
	return h.Offload
}

// Settled removes a settled call by ID from the active call slice.
func (h *Host) Settled(callID uint64) {
	for i, call := range h.Calls {
		if call.ID == callID {
			last := len(h.Calls) - 1
			copy(h.Calls[i:], h.Calls[i+1:])
			h.Calls[last] = nil
			h.Calls = h.Calls[:last]
			return
		}
	}
}

// Metadata returns the current host metadata for the run.
func (h *Host) Metadata() any {
	if h.MetadataFn != nil {
		return h.MetadataFn()
	}
	return nil
}

// HasRoundTripBlocker reports whether any host resource prevents transparent round-tripping.
func (h *Host) HasRoundTripBlocker() bool {
	return h.RoundTripBlocker
}

// SessionState marks a VM as belonging to a multi-call session.
type SessionState struct{}

// LiveRoots marks a VM as a non-snapshotable single-thread live session.
type LiveRoots struct{}

// VM represents the virtual machine state driven by a Program.
type VM struct {
	Host             Host
	Limits           Limits
	Start            time.Time
	CPU              *CPUMeter
	Slice            *SliceTracker
	PendingBlock     *PendingBlock
	Inbox            []TaskResult
	Frames           int
	StackBudget      int
	CooperativeBlock bool
	Suspended        bool
	SuspendWanted    bool
	Resumed          bool
	Outcome          *Outcome
	Fatal            *Diagnostic
	Session          *SessionState
	Live             *LiveRoots
	HeapLen          int
	SnapshotBaseHeap int
	GCPending        bool
	HeapMeterEnabled bool

	// Step and lifecycle hooks that concrete VM implementations or tests provide.
	CheckTimeFn      func(*VM) error
	CallMainFn       func(*VM, int)
	ContinueFramesFn func(*VM)
	DriveFn          func(*VM)
	GCPointFn        func(*VM)
	GCIdleFn         func(*VM)
	HeapPointFn      func(*VM, int)
	HeapWaitFn       func(*VM)
	StartStepFn      func(*VM)
	StartRoundTripFn func(*VM, uint32)
	BudgetUsedFn     func(*VM) (time.Duration, Carried)
	RebudgetFn       func(*VM)
	RestartCallsFn   func(*VM)
	FinishFn         func(*VM, string) Outcome
	OutcomeFn        func(*VM, string) Outcome
}

// CheckTime verifies whether the VM has exceeded its configured time limit.
func (vm *VM) CheckTime() error {
	if vm.CheckTimeFn != nil {
		return vm.CheckTimeFn(vm)
	}
	if vm.Limits.TimeoutMS != nil && !vm.Start.IsZero() {
		limit := time.Duration(*vm.Limits.TimeoutMS) * time.Millisecond
		if time.Since(vm.Start) >= limit {
			vm.Fatal = &Diagnostic{
				Kind:    DiagnosticTimeout,
				Message: "Execution timed out.",
			}
			return vm.Fatal
		}
	}
	return nil
}

// StartCPUMeter resets the VM's CPU meter for a new session call.
func (vm *VM) StartCPUMeter() {
	if vm.CPU != nil {
		vm.CPU.Start(0, Carried{})
	}
}

// StartStepBudget initializes or resets the VM's step budget.
func (vm *VM) StartStepBudget() {
	if vm.StartStepFn != nil {
		vm.StartStepFn(vm)
	}
}

// SliceStart initializes wall-clock compute slice accounting.
func (vm *VM) SliceStart(carried Carried) {
	if vm.Slice != nil && vm.Slice.Wall != nil {
		*vm.Slice.Wall = carried.SliceUsed
	}
}

// StartRoundTrip arms the VM's round-trip back-edge counter.
func (vm *VM) StartRoundTrip(every uint32) {
	if vm.StartRoundTripFn != nil {
		vm.StartRoundTripFn(vm, every)
	}
}

// ContinueFrames advances any active call frames.
func (vm *VM) ContinueFrames() {
	if vm.ContinueFramesFn != nil {
		vm.ContinueFramesFn(vm)
	}
}

// Drive runs microtasks and pending jobs.
func (vm *VM) Drive() {
	if vm.DriveFn != nil {
		vm.DriveFn(vm)
	}
}

// GCPoint executes a pending garbage-collection safe point.
func (vm *VM) GCPoint() {
	if vm.GCPointFn != nil {
		vm.GCPointFn(vm)
	}
}

// GCIdle executes idle garbage collection while waiting.
func (vm *VM) GCIdle() {
	if vm.GCIdleFn != nil {
		vm.GCIdleFn(vm)
	}
}

// HeapPoint updates the VM's heap meter at a safe point.
func (vm *VM) HeapPoint(delta int) {
	if vm.HeapPointFn != nil {
		vm.HeapPointFn(vm, delta)
	}
}

// HeapWait notifies the heap meter that the VM is entering a wait state.
func (vm *VM) HeapWait() {
	if vm.HeapWaitFn != nil {
		vm.HeapWaitFn(vm)
	}
}

// BudgetUsed returns the active time and carried budgets consumed so far.
func (vm *VM) BudgetUsed() (time.Duration, Carried) {
	if vm.BudgetUsedFn != nil {
		return vm.BudgetUsedFn(vm)
	}
	if vm.Start.IsZero() {
		return 0, Carried{}
	}
	return time.Since(vm.Start), Carried{}
}

// Rebudget recomputes VM budgets after restoring from a snapshot.
func (vm *VM) Rebudget() {
	if vm.RebudgetFn != nil {
		vm.RebudgetFn(vm)
	}
}

// Runtime provides compilation, snapshot capture/restore, and setup configuration
// for Programs.
type Runtime struct {
	setup RuntimeSetup

	// StartFn compiles code and prepares a fresh Running instance or returns a compile-failure Outcome.
	StartFn func(rt *Runtime, code Code, entryProto int, opts *ProgramOptions) (*Running, *Outcome)
	// StartForResumeFn prepares a fresh Running instance from a SnapshotHeader before restoring state.
	StartForResumeFn func(rt *Runtime, header SnapshotHeader) (*Running, error)
	// CaptureFn captures a VM's state into a Snapshot or returns a Refusal.
	CaptureFn func(vm *VM, params CaptureParams) (Snapshot, *Refusal)
	// RestoreFn restores snapshot state into a freshly prepared VM.
	RestoreFn func(vm *VM, state *Snapshot) error
	// ToBytesFn encodes a Snapshot to bytes.
	ToBytesFn func(state *Snapshot) []byte
	// FromBytesFn decodes a Snapshot from bytes.
	FromBytesFn func(data []byte) (Snapshot, error)
}

// NewRuntime creates a Runtime with the provided setup configuration.
func NewRuntime(setup RuntimeSetup) *Runtime {
	if setup.CompileStackBytes == 0 {
		setup.CompileStackBytes = DefaultCompileStackBytes
	}
	return &Runtime{setup: setup}
}

// Setup returns a copy of the runtime's configuration.
func (rt *Runtime) Setup() RuntimeSetup {
	if rt == nil {
		return RuntimeSetup{CompileStackBytes: DefaultCompileStackBytes}
	}
	s := rt.setup
	if s.CompileStackBytes == 0 {
		s.CompileStackBytes = DefaultCompileStackBytes
	}
	return s
}

func (rt *Runtime) startProgram(code Code, entryProto int, opts *ProgramOptions) (*Running, *Outcome) {
	if rt != nil && rt.StartFn != nil {
		return rt.StartFn(rt, code, entryProto, opts)
	}
	vm := &VM{}
	if opts != nil && opts.TimeoutMS > 0 {
		ms := uint64(opts.TimeoutMS)
		vm.Limits.TimeoutMS = &ms
	}
	return NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
}

func (rt *Runtime) captureSnapshot(vm *VM, params CaptureParams) (Snapshot, *Refusal) {
	if rt != nil && rt.CaptureFn != nil {
		return rt.CaptureFn(vm, params)
	}
	return Snapshot{
		Header: SnapshotHeader{
			Code:       params.Code,
			TypeScript: params.TypeScript,
			Active:     params.Active,
			Carried:    params.Carried,
			IsSession:  vm.Session != nil,
		},
		Data: []byte(params.Code),
	}, nil
}

func (rt *Runtime) snapshotToBytes(state *Snapshot) []byte {
	if rt != nil && rt.ToBytesFn != nil {
		return rt.ToBytesFn(state)
	}
	return state.Data
}

func (rt *Runtime) snapshotFromBytes(data []byte, template SnapshotHeader) (Snapshot, error) {
	if rt != nil && rt.FromBytesFn != nil {
		return rt.FromBytesFn(data)
	}
	copied := make([]byte, len(data))
	copy(copied, data)
	return Snapshot{
		Header: template,
		Data:   copied,
	}, nil
}
