// Package isojs is the public facade for the IsoJS runtime. It
// re-exports the program driver, capability providers, locale helpers,
// Test262 metadata parsing, thread CPU clocks, async execution primitives,
// session handles, heap statistics, foundation data types, snapshot
// extensions and byte serialization, bytecode decoding errors, compiled
// programs, runtime compile and translation options, streaming HTTP responses,
// and host function types from their implementation packages so embedders can depend on a single
// import path.
package isojs

import (
	"slices"
	"time"

	"github.com/aperturerobotics/isojs/bytecode"
	"github.com/aperturerobotics/isojs/collector"
	"github.com/aperturerobotics/isojs/compiler"
	"github.com/aperturerobotics/isojs/convert"
	"io"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/exec"
	"github.com/aperturerobotics/isojs/foundation"
	"github.com/aperturerobotics/isojs/host"
	"github.com/aperturerobotics/isojs/hostfunc"
	"github.com/aperturerobotics/isojs/locale"
	"github.com/aperturerobotics/isojs/program"
	"github.com/aperturerobotics/isojs/providers"
	"github.com/aperturerobotics/isojs/run"
	psruntime "github.com/aperturerobotics/isojs/runtime"
	"github.com/aperturerobotics/isojs/sessions"
	"github.com/aperturerobotics/isojs/snapshot"
	"github.com/aperturerobotics/isojs/streaming"
	"github.com/aperturerobotics/isojs/test262"
	"github.com/aperturerobotics/isojs/threadclock"
)

// GlobalNames returns the built-in global names bound in every program before
// any host globals, in binding order. The returned slice is a fresh copy that
// callers may modify freely.
func GlobalNames() []string {
	return slices.Clone(host.GlobalNames)
}

// Facade-level limits and run outcome kinds.
const (
	// DefaultMaxSourceBytes is the default maximum accepted program source size
	// in bytes.
	DefaultMaxSourceBytes = compiler.DefaultMaxSourceBytes

	// MaxValueDepthLimit is the maximum nesting depth allowed when converting
	// values across the host boundary.
	MaxValueDepthLimit = convert.MaxValueDepthLimit

	// RunOutcomeDone marks a RunOutcome whose run finished.
	RunOutcomeDone = program.RunOutcomeDone

	// RunOutcomeSuspended marks a RunOutcome whose run was suspended into a
	// snapshot.
	RunOutcomeSuspended = program.RunOutcomeSuspended
)

// Program driver types re-exported from isojs/program.
type (
	// Program drives one compiled program run or durable session.
	Program = program.Program
	// Running holds the live state of an in-progress run.
	Running = program.Running
	// RunningCall identifies a host call that is in progress.
	RunningCall = program.RunningCall
	// RunOutcome is the result of a resumable run: done or suspended.
	RunOutcome = program.RunOutcome
	// RunOutcomeKind distinguishes done from suspended run outcomes.
	RunOutcomeKind = program.RunOutcomeKind
	// Shared is the cross-goroutine state used to coordinate suspension.
	Shared = program.Shared
	// Suspended carries the snapshot of a suspended run.
	Suspended = program.Suspended
	// Suspender suspends a running Program from another goroutine.
	Suspender = program.Suspender
	// SuspendError reports why a suspension request was refused.
	SuspendError = program.SuspendError
	// SuspendWatch lets a VM observe pending suspension requests.
	SuspendWatch = program.SuspendWatch
	// Code is program source plus its language mode.
	Code = program.Code
	// Outcome is the final result of a finished run.
	Outcome = program.Outcome
	// Diagnostic describes a fatal or returned execution error.
	Diagnostic = program.Diagnostic
	// DiagnosticKind categorizes a Diagnostic.
	DiagnosticKind = program.DiagnosticKind
	// Limits holds per-run resource limits.
	Limits = program.Limits
	// ProgramOptions configures a single program run.
	ProgramOptions = program.ProgramOptions
	// Runtime compiles, starts, snapshots, and restores programs.
	Runtime = program.Runtime
	// RuntimeSetup configures a Runtime.
	RuntimeSetup = program.RuntimeSetup
	// Snapshot is the serialized state of a suspended run or saved session.
	Snapshot = program.Snapshot
	// SnapshotError reports an invalid or unusable snapshot.
	SnapshotError = program.SnapshotError
	// SnapshotHeader holds the metadata stored alongside snapshot data.
	SnapshotHeader = program.SnapshotHeader
	// Refusal explains why a snapshot could not be captured.
	Refusal = program.Refusal
	// RefusalKind categorizes a Refusal.
	RefusalKind = program.RefusalKind
	// RefusalCall identifies a host call that blocked a snapshot.
	RefusalCall = program.RefusalCall
	// VM is the virtual machine state driven by a Program.
	VM = program.VM
	// Host is the host-call bookkeeping attached to a VM.
	Host = program.Host
	// HostCall tracks one in-flight host call.
	HostCall = program.HostCall
	// CPUMeter measures active compute time for a run.
	CPUMeter = program.CPUMeter
	// Carried is budget usage carried across suspensions.
	Carried = program.Carried
	// TaskQueue buffers settled async host results.
	TaskQueue = program.TaskQueue
	// TaskResult is a settled async host result for one promise.
	TaskResult = program.TaskResult
	// Settlement is how an async host call settled.
	Settlement = program.Settlement
	// SettlementKind categorizes a Settlement.
	SettlementKind = program.SettlementKind
)

// ErrInterrupted is returned when a host call interrupts a running program.
var ErrInterrupted = program.ErrInterrupted

// New wraps vm in a Running for code using the default entry prototype.
func New(vm *VM, code string, typescript bool) *Running {
	return program.New(vm, code, typescript)
}

// NewWithEntry wraps vm in a Running for code starting at entryProto.
func NewWithEntry(vm *VM, code string, entryProto int, typescript bool) *Running {
	return program.NewWithEntry(vm, code, entryProto, typescript)
}

// NewProgram prepares a one-shot run of code on rt.
func NewProgram(rt *Runtime, code Code, opts *ProgramOptions) *Program {
	return program.NewProgram(rt, code, opts)
}

// NewProgramWithEntry prepares a one-shot run of code on rt starting at
// entryProto.
func NewProgramWithEntry(rt *Runtime, code Code, entryProto int, opts *ProgramOptions) *Program {
	return program.NewProgramWithEntry(rt, code, entryProto, opts)
}

// NewShared creates the coordination state used to suspend a run.
func NewShared() *Shared {
	return program.NewShared()
}

// NewRuntime creates a Runtime with the provided setup configuration.
func NewRuntime(setup RuntimeSetup) *Runtime {
	return program.NewRuntime(setup)
}

// NewSnapshotError creates a SnapshotError carrying message.
func NewSnapshotError(message string) *SnapshotError {
	return program.NewSnapshotError(message)
}

// Resume restores a suspended run from state so it can be continued on rt.
func Resume(rt *Runtime, state *Snapshot) (*Program, error) {
	return program.Resume(rt, state)
}

// NewSession starts a durable multi-call session evaluating code on rt.
func NewSession(rt *Runtime, code Code, opts *ProgramOptions) *Program {
	return program.NewSession(rt, code, opts)
}

// NewLiveSession starts a live session evaluating code on rt whose values may
// be held by the host between calls.
func NewLiveSession(rt *Runtime, code Code, opts *ProgramOptions) *Program {
	return program.NewLiveSession(rt, code, opts)
}

// RestoreSession restores a durable session previously saved into state.
func RestoreSession(rt *Runtime, state *Snapshot) (*Program, error) {
	return program.RestoreSession(rt, state)
}

// DoneOutcome wraps a finished Outcome as a RunOutcome.
func DoneOutcome(outcome Outcome) RunOutcome {
	return program.DoneOutcome(outcome)
}

// SuspendedOutcome wraps a Suspended state as a RunOutcome.
func SuspendedOutcome(suspended Suspended) RunOutcome {
	return program.SuspendedOutcome(suspended)
}

// Clock and random capability providers re-exported from
// isojs/providers.
type (
	// ClockProvider supplies the current wall-clock time to programs.
	ClockProvider = providers.ClockProvider
	// SystemClock reads the host system clock.
	SystemClock = providers.SystemClock
	// FixedClock reports a manually controlled time.
	FixedClock = providers.FixedClock
	// DisabledClock refuses all clock reads.
	DisabledClock = providers.DisabledClock
	// RandomProvider supplies random numbers to programs.
	RandomProvider = providers.RandomProvider
	// SeededRandom is a deterministic pseudo-random generator.
	SeededRandom = providers.SeededRandom
	// DisabledRandom refuses all random reads.
	DisabledRandom = providers.DisabledRandom
)

// Provider sentinel errors.
var (
	// ErrClockDisabled is returned by DisabledClock.
	ErrClockDisabled = providers.ErrClockDisabled
	// ErrRandomDisabled is returned by DisabledRandom.
	ErrRandomDisabled = providers.ErrRandomDisabled
)

// NewFixedClock returns a FixedClock reporting millis since the Unix epoch.
func NewFixedClock(millis int64) *FixedClock {
	return providers.NewFixedClock(millis)
}

// NewSeededRandom returns a deterministic SeededRandom initialized from seed.
func NewSeededRandom(seed uint64) *SeededRandom {
	return providers.NewSeededRandom(seed)
}

// LocaleTag is a parsed BCP-47 locale tag.
type LocaleTag = locale.Tag

// ErrInvalidLocaleTag is returned for malformed BCP-47 locale tags.
var ErrInvalidLocaleTag = locale.ErrInvalidTag

// ParseLocale parses a BCP-47 locale tag.
func ParseLocale(input string) (LocaleTag, error) {
	return locale.Parse(input)
}

// CanonicalizeLocale returns the canonical form of a BCP-47 locale tag.
func CanonicalizeLocale(input string) (string, error) {
	return locale.Canonicalize(input)
}

// CompareLocaleStrings compares a and b deterministically under tag, returning
// a negative, zero, or positive result.
func CompareLocaleStrings(a, b string, tag LocaleTag) int {
	return locale.CompareStrings(a, b, tag)
}

// Locale provider and formatting/collation option types re-exported from isojs/locale.
type (
	// LocaleProvider formats dates and numbers and compares strings according to locale rules.
	LocaleProvider = locale.LocaleProvider
	// FallbackLocale is a locale-independent provider using UTC ISO-8601 and plain decimals.
	FallbackLocale = locale.FallbackLocale
	// IcuLocale provides locale-aware date/number formatting and string collation.
	IcuLocale = locale.IcuLocale
	// DateKind selects which toLocale*String method formats a Date.
	DateKind = locale.DateKind
	// DateOptions holds resolved Intl.DateTimeFormat options for date formatting.
	DateOptions = locale.DateOptions
	// HourCycle specifies the clock hour cycle.
	HourCycle = locale.HourCycle
	// Style specifies preset formatting styles for dateStyle and timeStyle.
	Style = locale.Style
	// Width specifies display width for weekday, era, and dayPeriod.
	Width = locale.Width
	// Digits specifies numeric or two-digit representation for date/time fields.
	Digits = locale.Digits
	// Month specifies display formatting for month fields.
	Month = locale.Month
	// TimeZoneName specifies how the time zone name is formatted.
	TimeZoneName = locale.TimeZoneName
	// Numeric represents a Number or BigInt value passed to FormatNumber.
	Numeric = locale.Numeric
	// NumericKind discriminates between a floating-point Number and a BigInt.
	NumericKind = locale.NumericKind
	// NumberOptions holds resolved Intl.NumberFormat options for decimal formatting.
	NumberOptions = locale.NumberOptions
	// RoundingType corresponds to ECMA-402 [[RoundingType]].
	RoundingType = locale.RoundingType
	// RoundingMode specifies how fractional digits are rounded.
	RoundingMode = locale.RoundingMode
	// Grouping controls digit group separator placement.
	Grouping = locale.Grouping
	// SignDisplay controls when a plus or minus sign is displayed.
	SignDisplay = locale.SignDisplay
	// CollatorOptions holds resolved Intl.Collator options for localeCompare.
	CollatorOptions = locale.CollatorOptions
	// Usage specifies whether a collator is used for sorting or searching.
	Usage = locale.Usage
	// CaseFirst specifies whether uppercase or lowercase sorts first.
	CaseFirst = locale.CaseFirst
	// Sensitivity specifies which string differences affect collation.
	Sensitivity = locale.Sensitivity
)

// ResolveLocaleProvider returns host when non-nil, or the default IcuLocale provider.
func ResolveLocaleProvider(host LocaleProvider) LocaleProvider {
	return locale.ResolveLocaleProvider(host)
}

// NumericNumber constructs a Numeric holding a float64 Number.
func NumericNumber(n float64) Numeric {
	return locale.NumericNumber(n)
}

// NumericBigInt constructs a Numeric holding a decimal BigInt string.
func NumericBigInt(digits string) Numeric {
	return locale.NumericBigInt(digits)
}

// Test262 frontmatter metadata re-exported from isojs/test262.
type (
	// Test262Metadata holds parsed Test262 frontmatter fields.
	Test262Metadata = test262.Metadata
	// Test262Negative describes the expected failure of a negative test.
	Test262Negative = test262.Negative
)

// ErrMissingFrontmatter is returned when a Test262 source has no frontmatter.
var ErrMissingFrontmatter = test262.ErrMissingFrontmatter

// ParseTest262Frontmatter extracts and parses the frontmatter block of a
// Test262 source file.
func ParseTest262Frontmatter(source string) (Test262Metadata, error) {
	return test262.ParseFrontmatter(source)
}

// ThreadClock reads a thread's CPU time from any goroutine.
type ThreadClock = threadclock.ThreadClock

// CurrentThreadClock returns a ThreadClock bound to the calling OS thread.
func CurrentThreadClock() ThreadClock {
	return threadclock.Current()
}

// CurrentThreadClockNow reads the calling OS thread's CPU time directly. The
// boolean reports whether the platform measures real CPU time.
func CurrentThreadClockNow() (time.Duration, bool) {
	return threadclock.CurrentNow()
}

// Async execution primitives re-exported from isojs/exec.
type (
	// BoxFuture is a type-erased Future.
	BoxFuture[T any] = exec.BoxFuture[T]
	// Future is a pollable asynchronous computation.
	Future[T any] = exec.Future[T]
	// Poll is the result of polling a Future.
	Poll[T any] = exec.Poll[T]
	// Waker signals that a pending Future should be polled again.
	Waker = exec.Waker
	// WakerFunc adapts a plain function to the Waker interface.
	WakerFunc = exec.WakerFunc
	// ExecContext is passed to Future.Poll and carries its Waker.
	ExecContext = exec.Context
)

// Session handles re-exported from isojs/sessions.
type (
	// Session is a durable multi-call program session.
	Session = sessions.Session
	// LiveSession is a session whose values may be held between calls.
	LiveSession = sessions.LiveSession
	// Root is a host-held handle to a value inside a LiveSession.
	Root = sessions.Root
	// Args are the arguments passed to a host function.
	Args = sessions.Args
	// HostCtx gives host functions access to the calling VM.
	HostCtx = sessions.HostCtx
	// Val is a program value exposed to host code.
	Val = sessions.Val
)

// HeapStats is a snapshot of heap accounting and collection cost.
type HeapStats = collector.HeapStats

// Json is a decoded JSON value as exchanged with programs.
type Json = any

// Foundation types re-exported from isojs/foundation.
type (
	// Data is JSON data produced by a program, preserving object key order
	// and unpaired UTF-16 surrogates in strings and keys.
	Data = foundation.Data
	// Clock selects what a run's timeout and slice limits measure.
	Clock = foundation.Clock
	// Interrupted is the error reported when a run is interrupted by a host
	// call instead of completing with an outcome.
	Interrupted = foundation.Interrupted
)

// Snapshot extension and memory accounting types re-exported from
// isojs/snapshot.
type (
	// Extension is a composable unit of host capabilities installed once on a
	// runtime and contributed to every run.
	Extension = snapshot.Extension
	// AllocatedBytes is an approximate breakdown of heap and VM-table memory
	// allocated by a VM or session, in bytes.
	AllocatedBytes = snapshot.AllocatedBytes
)

// Snapshot byte serialization helpers re-exported from isojs/snapshot.

// FromBytes decodes a snapshot previously serialized with ToBytes. It returns
// a *snapshot.SnapshotError when raw is not a valid JSON object.
func FromBytes(raw []byte) (*snapshot.Snapshot, error) {
	return snapshot.FromBytes(raw)
}

// ToBytes serializes state to bytes suitable for storage or transmission. It
// returns nil for a nil or empty snapshot.
func ToBytes(state *snapshot.Snapshot) []byte {
	return snapshot.ToBytes(state)
}

// Runtime options and argument translation types re-exported from
// isojs/runtime.
type (
	// CompileOptions configures source compilation: TypeScript mode and the
	// line offset applied to diagnostics.
	CompileOptions = psruntime.CompileOptions
	// Run is a single execution's identity, heap measurements, and host
	// metadata.
	Run = psruntime.Run
	// Translate configures how program values in host-call arguments are
	// translated.
	Translate = psruntime.Translate
	// TranslateFunctions controls how program functions inside host-call
	// arguments are handled.
	TranslateFunctions = psruntime.TranslateFunctions
	// TranslatePromises controls how program promises inside host-call
	// arguments are handled.
	TranslatePromises = psruntime.TranslatePromises
)

// NewCompileOptions returns default CompileOptions: plain JavaScript with a
// line offset of zero.
func NewCompileOptions() CompileOptions {
	return psruntime.NewCompileOptions()
}

// NewRun creates a Run with an optional explicit id (a random id is generated
// lazily when empty) and initial metadata.
func NewRun(id string, metadata psruntime.Data) *Run {
	return psruntime.NewRun(id, metadata)
}

// Streaming HTTP response types re-exported from isojs/streaming.
type (
	// HttpBody supplies chunks of a streaming HTTP response body to the
	// program.
	HttpBody = streaming.HttpBody
	// StreamingResponse is a live HTTP response whose body the host streams
	// for as long as the program holds it.
	StreamingResponse = streaming.StreamingResponse
)

// NewStreamingResponse constructs a StreamingResponse with the given HTTP
// status and optional body. A nil body represents a bodyless response.
func NewStreamingResponse(status uint16, body HttpBody) *StreamingResponse {
	return streaming.New(status, body)
}

// DecodeError describes why serialized module bytes could not be decoded.
type DecodeError = bytecode.DecodeError

// Compiled program types re-exported from isojs/run.
type (
	// Compiled is an immutable, reusable compiled program that is safe to run
	// across goroutines.
	Compiled = run.Compiled
	// CompiledModule is an immutable compiled named module that is safe for
	// concurrent reuse.
	CompiledModule = run.CompiledModule
)

// Host function types re-exported from isojs/hostfunc.
type (
	// Call carries metadata for one invocation of a host function.
	Call = hostfunc.Call
	// CallType describes how calls to a HostFunction interact with the
	// program.
	CallType = hostfunc.CallType
	// DurableCall carries Call metadata together with the arguments passed to
	// a DurableFunction.
	DurableCall = hostfunc.DurableCall
	// DurableFunction is a host function whose pending work survives
	// suspension through start, wait, and cancel hooks.
	DurableFunction = hostfunc.DurableFunction
	// Failure is a structured host failure with a kind, message, and
	// suggestions.
	Failure = hostfunc.Failure
	// HostError is an error value thrown into the program by host code.
	HostError = hostfunc.HostError
	// HostFunction is a callable function exposed to programs by the host.
	HostFunction = hostfunc.HostFunction
	// HostResult is the success value or thrown value of a host call.
	HostResult = hostfunc.HostResult
	// HostString is a string crossing the host boundary, including strings
	// with unpaired UTF-16 surrogates.
	HostString = hostfunc.HostString
	// HostValue is a value exchanged between host code and programs.
	HostValue = hostfunc.HostValue
	// Namespace is a lazily resolved tree of host functions.
	Namespace = hostfunc.Namespace
	// Resolved is the result of resolving a Namespace path: a function, a
	// durable function, or a missing-member failure.
	Resolved = hostfunc.Resolved
	// Returned is the return type of a synchronous host function.
	Returned = hostfunc.Returned
	// SnapshotDecode restores a host value from snapshot data upon resume.
	SnapshotDecode = hostfunc.SnapshotDecode
	// SnapshotEncode encodes a host value containing host functions for snapshotting.
	SnapshotEncode = hostfunc.SnapshotEncode
	// SnapshotHooks encode and decode a host function's state across
	// snapshots.
	SnapshotHooks = hostfunc.SnapshotHooks
	// SuspendGuard prevents a run from suspending while it is active.
	SuspendGuard = hostfunc.SuspendGuard
	// TypedArray is a typed array or ArrayBuffer exchanged with programs.
	TypedArray = hostfunc.TypedArray
	// TypedKind identifies the element type of a TypedArray.
	TypedKind = hostfunc.TypedKind
)

// Engine and REPLSession re-exports from github.com/aperturerobotics/isojs/engine.
type (
	// Engine implements core.Engine using the IsoJS compiler and VM.
	Engine = engine.Engine
	// REPLSession holds a persistent IsoJS VM whose bindings survive across Eval calls.
	REPLSession = engine.Session
	// REPLSessionConfig configures a persistent IsoJS REPLSession.
	REPLSessionConfig = engine.SessionConfig
	// JSError wraps a thrown or rejected JavaScript error value.
	JSError = engine.JSError
)

// NewEngine returns a new Engine backed by the IsoJS compiler and VM.
func NewEngine() *Engine { return engine.New() }

// NewREPLSession creates a fresh persistent JS execution session writing to stdout.
func NewREPLSession(stdout io.Writer) *REPLSession { return engine.NewSession(stdout) }

// NewREPLSessionWithConfig creates a fresh persistent JS execution session with explicit config.
func NewREPLSessionWithConfig(cfg REPLSessionConfig) *REPLSession {
	return engine.NewSessionWithConfig(cfg)
}
