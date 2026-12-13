package mobile

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/aperturerobotics/isojs/core"
	"github.com/aperturerobotics/isojs/mobile/gpu"
)

// EncodeValues writes values a program hands its host as bytes for the app, instead of JSON:
// a step's output (Program.RunBytes) and a live run's posts. The package only carries the
// bytes; their format is the encoder's. Runs with an encoder pass program functions as
// markers; a marker in an argument of a host function the encoder doesn't handle fails the
// call with a TypeError, as a function does without markers.
type EncodeValues interface {
	// Check checks a program before it runs, from its first line: a failure refuses the run
	// (Runtime of its kind and message, nothing run).
	Check(firstLine string) *core.Failure
	// EmitName is the host global RunBytes defines; the program passes its output, or part
	// of it, to it.
	EmitName() string
	// MaxValueDepth is the deepest nesting a value may have where it crosses to or from the
	// host in runs with this encoder; nil keeps the language's default.
	MaxValueDepth() *uint32
	// Step is what one RunBytes keeps between its emit calls and its result, for a run with
	// this input.
	Step(input core.HostValue) EncodeStep
	// Live is what a live run keeps between its posts, and what it may do with its run.
	Live(ctx LiveContext) EncodePosts
}

// RejectKind says why an encoder's call fails.
type RejectKind uint8

const (
	// RejectFailure is a program error thrown at the call: uncaught, the run fails with
	// Runtime of its kind and message, at the call's line and column.
	RejectFailure RejectKind = iota
	// RejectFunction is a function in argument Arg (from 1) where none may go: a located
	// TypeError naming the argument and the call.
	RejectFunction
	// RejectThrow throws Value as it is, for the program to catch.
	RejectThrow
	// RejectEnd is a program error that isn't thrown: the live run ends at once with
	// Failed(Runtime) of its kind and message.
	RejectEnd
)

// Reject is why an encoder's call fails. Build one with FailureReject, FunctionReject,
// ThrowReject, or EndReject.
type Reject struct {
	Kind    RejectKind
	Failure core.Failure
	Arg     int
	Value   core.HostValue
}

// FailureReject returns a RejectFailure for f.
func FailureReject(f core.Failure) *Reject {
	return &Reject{Kind: RejectFailure, Failure: f}
}

// FunctionReject returns a RejectFunction for a function in argument arg (from 1).
func FunctionReject(arg int) *Reject {
	return &Reject{Kind: RejectFunction, Arg: arg}
}

// ThrowReject returns a RejectThrow that throws v.
func ThrowReject(v core.HostValue) *Reject {
	return &Reject{Kind: RejectThrow, Value: v}
}

// EndReject returns a RejectEnd that ends the live run with f.
func EndReject(f core.Failure) *Reject {
	return &Reject{Kind: RejectEnd, Failure: f}
}

// Reason describes the rejection: the failure's message, the argument holding a function,
// or the thrown value.
func (r *Reject) Reason() string {
	switch r.Kind {
	case RejectFailure, RejectEnd:
		return r.Failure.Message
	case RejectFunction:
		return fmt.Sprintf("argument %d contains a function", r.Arg)
	default:
		return (&core.ThrownError{Value: r.Value}).Error()
	}
}

// Error implements error with Reason.
func (r *Reject) Error() string {
	return r.Reason()
}

// EncodeStep is one RunBytes: the emit global's calls, then the run's result.
type EncodeStep interface {
	// Emit takes the emit global's arguments.
	Emit(args []core.HostValue) *Reject
	// Failure is a program error the emitted values make, which fails the step whatever the
	// run did.
	Failure() *core.Failure
	// Finish returns the bytes, from the run's result (program functions in it as markers).
	Finish(result core.Data) ([]byte, *core.Failure)
}

// EncodePosts is a live run's posts. It may hold posts back (a rate) and hand them over
// later: the run asks for them when Due says, as soon as the program waits, and takes them
// all when it ends unless the app stopped it. Embed BaseEncodePosts for the defaults.
type EncodePosts interface {
	// Post returns the bytes to hand to the app for a post at now (none, one or several),
	// and what the program's post call returns.
	Post(message core.HostValue, now time.Time) ([][]byte, core.HostValue, *Reject)
	// Due returns the posts held back that are due by now.
	Due(now time.Time) [][]byte
	// NextDue reports when the next post held back is due, if one is.
	NextDue() (time.Time, bool)
	// Release returns every post held back, as the run ends (not when the app stops it).
	Release() [][]byte
	// Delivered tells of a message the app delivered to the program, before the run's next
	// post or receive.
	Delivered(message core.HostValue)
	// Input returns the run's input as the program's input function returns it.
	Input(input core.HostValue) core.HostValue
	// Received returns the bytes to hand to the app for a message the program received.
	Received(message core.HostValue) [][]byte
	// Surfaces is where the app's surfaces go (LiveRun.AttachSurface), asked once as the run
	// starts; nil if the encoder has none.
	Surfaces() LiveSurfaces
	// Ended tells that the run ended (it won't post again): release what it holds.
	Ended()
	// Recorded returns what the encoder recorded of the run's GPU posts, for tests.
	Recorded() []string
	// Save returns what a snapshot keeps of it, for Load in the restored run.
	Save() core.Data
	// Load restores what Save kept.
	Load(saved core.Data)
}

// BaseEncodePosts provides the default behavior of every EncodePosts method but Post:
// nothing held back, the input as it is, no surfaces, and nothing saved.
type BaseEncodePosts struct{}

// Due returns no posts.
func (BaseEncodePosts) Due(time.Time) [][]byte { return nil }

// NextDue reports no post held back.
func (BaseEncodePosts) NextDue() (time.Time, bool) { return time.Time{}, false }

// Release returns no posts.
func (BaseEncodePosts) Release() [][]byte { return nil }

// Delivered ignores the message.
func (BaseEncodePosts) Delivered(core.HostValue) {}

// Input returns input unchanged.
func (BaseEncodePosts) Input(input core.HostValue) core.HostValue { return input }

// Received returns no bytes.
func (BaseEncodePosts) Received(core.HostValue) [][]byte { return nil }

// Surfaces returns no surfaces.
func (BaseEncodePosts) Surfaces() LiveSurfaces { return nil }

// Ended does nothing.
func (BaseEncodePosts) Ended() {}

// Recorded returns nothing.
func (BaseEncodePosts) Recorded() []string { return nil }

// Save keeps nothing.
func (BaseEncodePosts) Save() core.Data { return core.NullData() }

// Load ignores saved.
func (BaseEncodePosts) Load(core.Data) {}

// LiveSurfaces is where an encoder puts the surfaces an app attaches to a live run's canvases.
type LiveSurfaces interface {
	// Attach places surface, width by height physical pixels, for canvas key.
	Attach(key string, surface *gpu.GpuSurface, width, height uint32)
	// Detach removes the surface of canvas key.
	Detach(key string)
}

// ValueEncoder is an encoder for Program.RunBytes and live runs (see EncodeValues).
type ValueEncoder struct {
	values EncodeValues
}

// NewValueEncoder wraps values in a ValueEncoder.
func NewValueEncoder(values EncodeValues) *ValueEncoder {
	return &ValueEncoder{values: values}
}

// EmitName returns the host global RunBytes defines for the program's output.
func (e *ValueEncoder) EmitName() string {
	return e.values.EmitName()
}

// MaxValueDepth returns the encoder's value nesting limit, or nil for the default.
func (e *ValueEncoder) MaxValueDepth() *uint32 {
	return e.values.MaxValueDepth()
}

// Check checks a program's first line before it runs.
func (e *ValueEncoder) Check(firstLine string) *core.Failure {
	return e.values.Check(firstLine)
}

// Step starts one RunBytes for a run with input.
func (e *ValueEncoder) Step(input core.HostValue) EncodeStep {
	return e.values.Step(input)
}

// Live starts the posts of a live run.
func (e *ValueEncoder) Live(ctx LiveContext) EncodePosts {
	return e.values.Live(ctx)
}

// String names the encoder by its emit global.
func (e *ValueEncoder) String() string {
	return fmt.Sprintf("ValueEncoder(%s)", e.values.EmitName())
}

// marked reports whether v holds a function marker anywhere.
func marked(v core.HostValue) bool {
	switch v.Kind {
	case core.KindMarkedFunction:
		return true
	case core.KindArray:
		for _, item := range v.Array {
			if marked(item) {
				return true
			}
		}
	case core.KindObject:
		for _, field := range v.Object {
			if marked(field.Value) {
				return true
			}
		}
	}
	return false
}

// Thrown is what a call with an encoder threw, as the run's error names it. The language
// locates only the errors a host throws as located errors, which have no kind of their own:
// an encoder's failure is thrown as a located Error, so the run's error is at the call, then
// given its own kind there. The zero value is ready to use.
type Thrown struct {
	mu    sync.Mutex
	named *named
}

// named is the message of a thrown failure and the kind the run's error takes for it.
type named struct {
	message string
	kind    string
}

// Throw returns what the call throws for reject, and false for a RejectEnd, which is not thrown.
func (t *Thrown) Throw(reject Reject, label string) (core.HostValue, bool) {
	switch reject.Kind {
	case RejectThrow:
		return reject.Value, true
	case RejectEnd:
		return core.HostValue{}, false
	case RejectFunction:
		return t.Function(label, reject.Arg), true
	default:
		t.Named(reject.Failure.Kind, reject.Failure.Message)
		return core.LocatedError("Error", reject.Failure.Message), true
	}
}

// Named has the run's error take kind when it is the error of message thrown (a host
// function's own kind).
func (t *Thrown) Named(kind, message string) {
	t.mu.Lock()
	t.named = &named{message: message, kind: kind}
	t.mu.Unlock()
}

// Function returns the located TypeError for a function where none may go, in argument arg
// of the call label.
func (t *Thrown) Function(label string, arg int) core.HostValue {
	return core.LocatedError("TypeError", functionMessage(label, arg))
}

// Name gives err the recorded kind when it is the failure thrown: a Runtime error of kind
// ExecutionFailure whose reason holds the thrown message. The record is used up either way.
func (t *Thrown) Name(err *IsoJSError) {
	t.mu.Lock()
	n := t.named
	t.named = nil
	t.mu.Unlock()
	if n == nil || err == nil {
		return
	}
	if err.Kind == ErrorRuntime && err.RuntimeKind == "ExecutionFailure" && strings.Contains(err.ReasonText, n.message) {
		err.RuntimeKind = n.kind
	}
}

// functionMessage is the runtime's message for a function in a host call's argument.
func functionMessage(label string, arg int) string {
	return fmt.Sprintf("Argument %d to %s contains a function, which cannot be passed to the host.", arg, label)
}
