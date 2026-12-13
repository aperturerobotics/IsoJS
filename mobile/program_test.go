package mobile

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/aperturerobotics/isojs/core"
)

type stubEngine struct {
	compileFn func(source string) (core.Compiled, *core.Diagnostic)
	execFn    func(compiled core.Compiled, cfg core.ExecuteConfig) core.Outcome
}

func (s *stubEngine) Compile(source string) (core.Compiled, *core.Diagnostic) {
	if s.compileFn != nil {
		return s.compileFn(source)
	}
	return core.Compiled{Source: source, Engine: s}, nil
}

func (s *stubEngine) CompileModule(source string, name string) (core.CompiledModule, *core.Diagnostic) {
	return core.CompiledModule{Name: name, Source: source, Engine: s}, nil
}

func (s *stubEngine) Execute(compiled core.Compiled, cfg core.ExecuteConfig) core.Outcome {
	if s.execFn != nil {
		return s.execFn(compiled, cfg)
	}
	return core.Outcome{Data: core.Data{Value: core.Undefined()}}
}

func withStubEngine(t *testing.T, eng core.Engine) {
	t.Helper()
	prev := core.SetDefaultEngine(eng)
	t.Cleanup(func() {
		core.SetDefaultEngine(prev)
	})
}

func u64Ptr(v uint64) *uint64 { return &v }
func u32Ptr(v uint32) *uint32 { return &v }

// diagnose turns a host function's error into the runtime diagnostic a run reports: a
// thrown located Error is an ExecutionFailure, other thrown errors keep their kind, and a
// failure keeps its own.
func diagnose(err error) *core.Diagnostic {
	diag := &core.Diagnostic{Kind: core.DiagnosticRuntime, RuntimeKind: "Error", Message: err.Error()}
	var thrown *core.ThrownError
	var failure core.Failure
	switch {
	case errors.As(err, &thrown) && thrown.Value.ErrKind == "Error":
		diag.RuntimeKind = "ExecutionFailure"
	case errors.As(err, &thrown) && thrown.Value.ErrKind != "":
		diag.RuntimeKind = thrown.Value.ErrKind
	case errors.As(err, &failure):
		diag.RuntimeKind = failure.Kind
	}
	return diag
}

func findGlobal(globals []core.NamedGlobal, name string) (core.HostValue, bool) {
	for _, g := range globals {
		if g.Name == name {
			return g.Value, true
		}
	}
	return core.Undefined(), false
}

func TestNewProgramAndSyntaxError(t *testing.T) {
	prog, err := NewProgram("return __input();", "")
	if err != nil {
		t.Fatalf("NewProgram failed: %v", err)
	}
	if prog.inputName != DefaultInputName {
		t.Fatalf("expected default input name %q, got %q", DefaultInputName, prog.inputName)
	}

	_, err = NewProgram("function broken( {", "__input")
	if err == nil {
		t.Fatal("expected syntax error for malformed source")
	}
	var psErr *IsoJSError
	if !errors.As(err, &psErr) || psErr.Kind != ErrorSyntax {
		t.Fatalf("expected ErrorSyntax, got %v", err)
	}
}

func TestProgramRunJSONAndOptions(t *testing.T) {
	prog, err := NewProgram("return __input();", "__input")
	if err != nil {
		t.Fatalf("NewProgram failed: %v", err)
	}

	out, err := prog.Run("{\"b\":1,\"a\":\"hello\",\"nested\":[true,null]}", RunOptions{})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if out != "{\"b\":1,\"a\":\"hello\",\"nested\":[true,null]}" {
		t.Fatalf("unexpected JSON output: %s", out)
	}

	// Undefined result maps to JSON "null".
	undefProg, err := NewProgram("undefined", "__input")
	if err != nil {
		t.Fatalf("NewProgram failed: %v", err)
	}
	out, err = undefProg.Run("{}", RunOptions{})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if out != "null" {
		t.Fatalf("expected null for undefined, got %q", out)
	}

	// timeout_ms == 0 must fail with InvalidInput.
	_, err = prog.Run("{}", RunOptions{TimeoutMs: u64Ptr(0)})
	var psErr *IsoJSError
	if !errors.As(err, &psErr) || psErr.Kind != ErrorInvalidInput || psErr.Reason() != "timeout_ms must be at least 1" {
		t.Fatalf("expected timeout_ms InvalidInput, got %v", err)
	}

	// Invalid JSON input must fail with InvalidInput.
	_, err = prog.Run("{bad json", RunOptions{})
	if !errors.As(err, &psErr) || psErr.Kind != ErrorInvalidInput {
		t.Fatalf("expected InvalidInput for bad JSON, got %v", err)
	}

	// max_output_bytes limit must fail with OutputTooLarge.
	_, err = prog.Run("{\"hello\":\"world\"}", RunOptions{MaxOutputBytes: u64Ptr(5)})
	if !errors.As(err, &psErr) || psErr.Kind != ErrorOutputTooLarge || psErr.MaxOutputBytes != 5 {
		t.Fatalf("expected OutputTooLarge(5), got %v", err)
	}
	wantMsg := "the result is 17 bytes of JSON, over the limit of 5"
	if psErr.Reason() != wantMsg {
		t.Fatalf("expected reason %q, got %q", wantMsg, psErr.Reason())
	}
}

func TestProgramMultipleInputReadsAndConcurrency(t *testing.T) {
	eng := &stubEngine{
		execFn: func(_ core.Compiled, cfg core.ExecuteConfig) core.Outcome {
			fn, ok := findGlobal(cfg.Globals, "myInput")
			if !ok {
				return core.Outcome{Diagnostic: &core.Diagnostic{Kind: core.DiagnosticRuntime, Message: "missing input global"}}
			}
			first, err := fn.CallFn(nil, &core.CallContext{})
			if err != nil {
				return core.Outcome{Diagnostic: &core.Diagnostic{Kind: core.DiagnosticRuntime, Message: err.Error()}}
			}
			second, err := fn.CallFn(nil, &core.CallContext{})
			if err != nil {
				return core.Outcome{Diagnostic: &core.Diagnostic{Kind: core.DiagnosticRuntime, Message: err.Error()}}
			}
			return core.Outcome{Data: core.Data{Value: core.ArrayValue([]core.HostValue{first, second})}}
		},
	}
	withStubEngine(t, eng)

	prog, err := NewProgram("dual", "myInput")
	if err != nil {
		t.Fatalf("NewProgram failed: %v", err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			input := fmt.Sprintf("{\"id\":%d}", id)
			got, runErr := prog.Run(input, RunOptions{})
			if runErr != nil {
				t.Errorf("concurrent Run(%d) failed: %v", id, runErr)
				return
			}
			want := fmt.Sprintf("[{\"id\":%d},{\"id\":%d}]", id, id)
			if got != want {
				t.Errorf("concurrent Run(%d) = %s, want %s", id, got, want)
			}
		}(i)
	}
	wg.Wait()
}

type testEncodeStep struct {
	mu      sync.Mutex
	emitted [][]core.HostValue
	reject  *Reject
	fail    *core.Failure
	finish  func(core.Data, [][]core.HostValue) ([]byte, *core.Failure)
}

func (s *testEncodeStep) Emit(args []core.HostValue) *Reject {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reject != nil {
		return s.reject
	}
	copied := make([]core.HostValue, len(args))
	copy(copied, args)
	s.emitted = append(s.emitted, copied)
	return nil
}

func (s *testEncodeStep) Failure() *core.Failure {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fail
}

func (s *testEncodeStep) Finish(result core.Data) ([]byte, *core.Failure) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finish != nil {
		return s.finish(result, s.emitted)
	}
	return []byte(result.ToJSONString()), nil
}

type testEncoderBackend struct {
	emitName string
	maxDepth *uint32
	checkFn  func(firstLine string) *core.Failure
	stepFn   func(input core.HostValue) EncodeStep
	liveFn   func(ctx LiveContext) EncodePosts
}

func (b *testEncoderBackend) EmitName() string       { return b.emitName }
func (b *testEncoderBackend) MaxValueDepth() *uint32 { return b.maxDepth }
func (b *testEncoderBackend) Check(first string) *core.Failure {
	if b.checkFn != nil {
		return b.checkFn(first)
	}
	return nil
}
func (b *testEncoderBackend) Step(input core.HostValue) EncodeStep {
	return b.stepFn(input)
}
func (b *testEncoderBackend) Live(ctx LiveContext) EncodePosts {
	if b.liveFn != nil {
		return b.liveFn(ctx)
	}
	return &testPosts{}
}

func TestProgramRunBytesEncoderFlows(t *testing.T) {
	var executed atomic.Int32
	eng := &stubEngine{
		execFn: func(compiled core.Compiled, cfg core.ExecuteConfig) core.Outcome {
			executed.Add(1)
			if cfg.Translate.Functions != core.TranslateMark {
				return core.Outcome{Diagnostic: &core.Diagnostic{Kind: core.DiagnosticRuntime, Message: "expected TranslateMark"}}
			}
			if cfg.Limits.MaxValueDepth == nil || *cfg.Limits.MaxValueDepth != 12 {
				return core.Outcome{Diagnostic: &core.Diagnostic{Kind: core.DiagnosticRuntime, Message: "missing MaxValueDepth"}}
			}
			emitFn, _ := findGlobal(cfg.Globals, "__emit")
			inputFn, _ := findGlobal(cfg.Globals, "__input")

			switch compiled.Source {
			case "// ok\nemit":
				_, err := emitFn.CallFn([]core.HostValue{core.StringValue("ping")}, &core.CallContext{})
				if err != nil {
					return core.Outcome{Diagnostic: &core.Diagnostic{Kind: core.DiagnosticRuntime, Message: err.Error()}}
				}
				val, _ := inputFn.CallFn(nil, &core.CallContext{})
				return core.Outcome{Data: core.Data{Value: val}}
			case "// ok\nmarked-input":
				_, err := inputFn.CallFn([]core.HostValue{core.MarkedFunctionValue(7)}, &core.CallContext{})
				if err != nil {
					return core.Outcome{Diagnostic: diagnose(err)}
				}
				return core.Outcome{Data: core.Data{Value: core.Undefined()}}
			default:
				_, err := emitFn.CallFn([]core.HostValue{core.StringValue("bad")}, &core.CallContext{})
				if err != nil {
					return core.Outcome{Diagnostic: diagnose(err)}
				}
				return core.Outcome{Data: core.Data{Value: core.Undefined()}}
			}
		},
	}
	withStubEngine(t, eng)

	// 1. Pre-flight check refusal must prevent execution.
	refuseEnc := NewValueEncoder(&testEncoderBackend{
		emitName: "__emit",
		maxDepth: u32Ptr(12),
		checkFn: func(firstLine string) *core.Failure {
			if firstLine != "// ok" {
				return &core.Failure{Kind: "FormatError", Message: "bad header"}
			}
			return nil
		},
		stepFn: func(_ core.HostValue) EncodeStep { return &testEncodeStep{} },
	})
	badProg, _ := NewProgram("// bad\nemit", "__input")
	_, err := badProg.RunBytes("{\"x\":1}", refuseEnc, RunOptions{})
	var psErr *IsoJSError
	if !errors.As(err, &psErr) || psErr.Kind != ErrorRuntime || psErr.RuntimeKind != "FormatError" || psErr.Reason() != "bad header" {
		t.Fatalf("expected FormatError refusal, got %v", err)
	}
	if executed.Load() != 0 {
		t.Fatalf("expected refused program not to execute, executed=%d", executed.Load())
	}

	// 2. Successful emit + finish + max_output_bytes check.
	okEnc := NewValueEncoder(&testEncoderBackend{
		emitName: "__emit",
		maxDepth: u32Ptr(12),
		stepFn: func(_ core.HostValue) EncodeStep {
			return &testEncodeStep{
				finish: func(res core.Data, emitted [][]core.HostValue) ([]byte, *core.Failure) {
					return []byte(fmt.Sprintf("%s|%s", emitted[0][0].Str, res.ToJSONString())), nil
				},
			}
		},
	})
	okProg, _ := NewProgram("// ok\nemit", "__input")
	gotBytes, err := okProg.RunBytes("{\"x\":1}", okEnc, RunOptions{})
	if err != nil {
		t.Fatalf("RunBytes failed: %v", err)
	}
	if !bytes.Equal(gotBytes, []byte("ping|{\"x\":1}")) {
		t.Fatalf("unexpected encoded bytes: %q", string(gotBytes))
	}

	_, err = okProg.RunBytes("{\"x\":1}", okEnc, RunOptions{MaxOutputBytes: u64Ptr(4)})
	if !errors.As(err, &psErr) || psErr.Kind != ErrorOutputTooLarge || psErr.Reason() != "the result is 12 bytes encoded, over the limit of 4" {
		t.Fatalf("expected encoded OutputTooLarge, got %v", err)
	}

	// 3. Marked function passed to __input fails with TypeError preserved by Thrown.
	markedProg, _ := NewProgram("// ok\nmarked-input", "__input")
	_, err = markedProg.RunBytes("{}", okEnc, RunOptions{})
	if !errors.As(err, &psErr) || psErr.Kind != ErrorRuntime || psErr.RuntimeKind != "TypeError" {
		t.Fatalf("expected TypeError for marked function argument, got %v", err)
	}

	// 4. Emit rejection preserves custom kind via Thrown.Name.
	rejectEnc := NewValueEncoder(&testEncoderBackend{
		emitName: "__emit",
		maxDepth: u32Ptr(12),
		stepFn: func(_ core.HostValue) EncodeStep {
			return &testEncodeStep{reject: FailureReject(core.Failure{Kind: "EncodeReject", Message: "cannot encode"})}
		},
	})
	rejProg, _ := NewProgram("// ok\nreject", "__input")
	_, err = rejProg.RunBytes("{}", rejectEnc, RunOptions{})
	if !errors.As(err, &psErr) || psErr.Kind != ErrorRuntime || psErr.RuntimeKind != "EncodeReject" {
		t.Fatalf("expected EncodeReject, got %v", err)
	}

	// An emit call's RejectEnd ends the run with its failure, which nothing renames.
	endEnc := NewValueEncoder(&testEncoderBackend{
		emitName: "__emit",
		maxDepth: u32Ptr(12),
		stepFn: func(_ core.HostValue) EncodeStep {
			return &testEncodeStep{reject: EndReject(core.Failure{Kind: "Stopped", Message: "encoder ended"})}
		},
	})
	_, err = rejProg.RunBytes("{}", endEnc, RunOptions{})
	if !errors.As(err, &psErr) || psErr.RuntimeKind != "Stopped" || psErr.Reason() != "encoder ended" {
		t.Fatalf("expected Stopped end, got %v", err)
	}

	// A thrown value reaches the program as it is.
	throwEnc := NewValueEncoder(&testEncoderBackend{
		emitName: "__emit",
		maxDepth: u32Ptr(12),
		stepFn: func(_ core.HostValue) EncodeStep {
			return &testEncodeStep{reject: ThrowReject(core.LocatedError("RangeError", "out of range"))}
		},
	})
	_, err = rejProg.RunBytes("{}", throwEnc, RunOptions{})
	if !errors.As(err, &psErr) || psErr.RuntimeKind != "RangeError" {
		t.Fatalf("expected RangeError, got %v", err)
	}

	// 5. step.Failure() takes precedence over execution result.
	stepFailEnc := NewValueEncoder(&testEncoderBackend{
		emitName: "__emit",
		maxDepth: u32Ptr(12),
		stepFn: func(_ core.HostValue) EncodeStep {
			return &testEncodeStep{fail: &core.Failure{Kind: "StepFailed", Message: "view broken"}}
		},
	})
	_, err = okProg.RunBytes("{}", stepFailEnc, RunOptions{})
	if !errors.As(err, &psErr) || psErr.Kind != ErrorRuntime || psErr.RuntimeKind != "StepFailed" {
		t.Fatalf("expected StepFailed precedence, got %v", err)
	}
}

func TestRunSessionSharedFieldsAndValidation(t *testing.T) {
	prog, err := NewProgram("return __input();", "__input")
	if err != nil {
		t.Fatalf("NewProgram failed: %v", err)
	}

	// Session requires a JSON object.
	_, err = prog.Session("[1,2,3]")
	var psErr *IsoJSError
	if !errors.As(err, &psErr) || psErr.Kind != ErrorInvalidInput || psErr.Reason() != "the session's fields must be a JSON object" {
		t.Fatalf("expected non-object session error, got %v", err)
	}

	sess, err := prog.Session("{\"shared\":true,\"override\":\"old\"}")
	if err != nil {
		t.Fatalf("Session failed: %v", err)
	}

	// Per-run input must also be a JSON object.
	_, err = sess.Run("\"not-an-object\"", RunOptions{})
	if !errors.As(err, &psErr) || psErr.Kind != ErrorInvalidInput || psErr.Reason() != "the input must be a JSON object" {
		t.Fatalf("expected non-object input error, got %v", err)
	}

	// Shared fields precede per-run fields; per-run fields override duplicate keys.
	out, err := sess.Run("{\"override\":\"new\",\"extra\":42}", RunOptions{})
	if err != nil {
		t.Fatalf("Session.Run failed: %v", err)
	}
	if out != "{\"shared\":true,\"override\":\"new\",\"extra\":42}" {
		t.Fatalf("unexpected merged output: %s", out)
	}
}

type recordingLiveHandler struct {
	mu       sync.Mutex
	exit     LiveExit
	exitErr  *IsoJSError
	exitDone chan struct{}
}

func (h *recordingLiveHandler) OnPosts(string)      {}
func (h *recordingLiveHandler) OnPostsBytes([]byte) {}
func (h *recordingLiveHandler) OnExit(exit LiveExit, err *IsoJSError) {
	h.mu.Lock()
	h.exit = exit
	h.exitErr = err
	h.mu.Unlock()
	close(h.exitDone)
}

func TestStartLiveLifecycleAndEncoderCheck(t *testing.T) {
	prog, err := NewProgram("// header\nreturn __input();", "__input")
	if err != nil {
		t.Fatalf("NewProgram failed: %v", err)
	}

	// Encoder refusal prevents live start.
	refuseEnc := NewValueEncoder(&testEncoderBackend{
		emitName: "__emit",
		checkFn: func(string) *core.Failure {
			return &core.Failure{Kind: "Refused", Message: "nope"}
		},
		stepFn: func(core.HostValue) EncodeStep { return &testEncodeStep{} },
	})
	_, err = prog.StartLive("{}", nil, LiveOptions{}, nil, refuseEnc)
	var psErr *IsoJSError
	if !errors.As(err, &psErr) || psErr.Kind != ErrorRuntime || psErr.RuntimeKind != "Refused" {
		t.Fatalf("expected Refused error, got %v", err)
	}

	// Invalid JSON fails synchronously.
	_, err = prog.StartLive("{bad", nil, LiveOptions{}, nil, nil)
	if !errors.As(err, &psErr) || psErr.Kind != ErrorInvalidInput {
		t.Fatalf("expected InvalidInput, got %v", err)
	}

	// Valid live run completes and notifies handler.
	handler := &recordingLiveHandler{exitDone: make(chan struct{})}
	live, err := prog.StartLive("{\"ok\":true}", handler, LiveOptions{}, nil, nil)
	if err != nil {
		t.Fatalf("StartLive failed: %v", err)
	}
	live.Wait()
	<-handler.exitDone
	if handler.exit != LiveExitCompleted || handler.exitErr != nil {
		t.Fatalf("expected LiveExitCompleted, got exit=%v err=%v", handler.exit, handler.exitErr)
	}
}

func TestRunSessionRunBytes(t *testing.T) {
	eng := &stubEngine{
		execFn: func(_ core.Compiled, cfg core.ExecuteConfig) core.Outcome {
			emitFn, _ := findGlobal(cfg.Globals, "__emit")
			inputFn, _ := findGlobal(cfg.Globals, "__input")
			if _, err := emitFn.CallFn([]core.HostValue{core.StringValue("hi")}, &core.CallContext{}); err != nil {
				return core.Outcome{Diagnostic: diagnose(err)}
			}
			val, _ := inputFn.CallFn(nil, &core.CallContext{})
			return core.Outcome{Data: core.Data{Value: val}}
		},
	}
	withStubEngine(t, eng)

	var stepInput core.HostValue
	enc := NewValueEncoder(&testEncoderBackend{
		emitName: "__emit",
		stepFn: func(input core.HostValue) EncodeStep {
			stepInput = input
			return &testEncodeStep{
				finish: func(res core.Data, emitted [][]core.HostValue) ([]byte, *core.Failure) {
					return []byte(fmt.Sprintf("%s|%s", emitted[0][0].Str, res.ToJSONString())), nil
				},
			}
		},
	})

	prog, err := NewProgram("session-bytes", "__input")
	if err != nil {
		t.Fatalf("NewProgram failed: %v", err)
	}
	sess, err := prog.Session("{\"shared\":1}")
	if err != nil {
		t.Fatalf("Session failed: %v", err)
	}
	got, err := sess.RunBytes("{\"own\":2}", enc, RunOptions{})
	if err != nil {
		t.Fatalf("RunBytes failed: %v", err)
	}
	if want := "hi|{\"shared\":1,\"own\":2}"; string(got) != want {
		t.Fatalf("RunBytes = %q, want %q", got, want)
	}
	if js := (core.Data{Value: stepInput}).ToJSONString(); js != "{\"shared\":1,\"own\":2}" {
		t.Fatalf("step input = %s, want merged fields", js)
	}
}

func TestRunSessionMultipleInputReads(t *testing.T) {
	eng := &stubEngine{
		execFn: func(_ core.Compiled, cfg core.ExecuteConfig) core.Outcome {
			fn, _ := findGlobal(cfg.Globals, "__input")
			vals := make([]core.HostValue, 3)
			for i := range vals {
				v, err := fn.CallFn(nil, &core.CallContext{})
				if err != nil {
					return core.Outcome{Diagnostic: diagnose(err)}
				}
				vals[i] = v
			}
			return core.Outcome{Data: core.Data{Value: core.ArrayValue(vals)}}
		},
	}
	withStubEngine(t, eng)

	prog, err := NewProgram("triple", "__input")
	if err != nil {
		t.Fatalf("NewProgram failed: %v", err)
	}
	sess, err := prog.Session("{\"a\":[1]}")
	if err != nil {
		t.Fatalf("Session failed: %v", err)
	}
	for i := 0; i < 2; i++ {
		out, err := sess.Run("{\"b\":true}", RunOptions{})
		if err != nil {
			t.Fatalf("Run %d failed: %v", i, err)
		}
		want := "[{\"a\":[1],\"b\":true},{\"a\":[1],\"b\":true},{\"a\":[1],\"b\":true}]"
		if out != want {
			t.Fatalf("Run %d = %s, want %s", i, out, want)
		}
	}
}

func TestRunOptionsForwardedToExecuteConfig(t *testing.T) {
	var cfgSeen core.ExecuteConfig
	eng := &stubEngine{
		execFn: func(_ core.Compiled, cfg core.ExecuteConfig) core.Outcome {
			cfgSeen = cfg
			return core.Outcome{Data: core.Data{Value: core.Undefined()}}
		},
	}
	withStubEngine(t, eng)

	prog, err := NewProgram("limits", "__input")
	if err != nil {
		t.Fatalf("NewProgram failed: %v", err)
	}
	opts := RunOptions{
		TimeoutMs:    u64Ptr(250),
		MaxHeapBytes: u64Ptr(1 << 20),
		ProgramLines: &ProgramLines{First: 3, Last: 9},
	}
	if _, err := prog.Run("{}", opts); err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if cfgSeen.Limits.TimeoutMs == nil || *cfgSeen.Limits.TimeoutMs != 250 {
		t.Fatalf("TimeoutMs not forwarded: %v", cfgSeen.Limits.TimeoutMs)
	}
	if cfgSeen.Limits.MaxHeapBytes == nil || *cfgSeen.Limits.MaxHeapBytes != 1<<20 {
		t.Fatalf("MaxHeapBytes not forwarded: %v", cfgSeen.Limits.MaxHeapBytes)
	}
	if cfgSeen.ProgramLines == nil || *cfgSeen.ProgramLines != (core.ProgramLineRange{First: 3, Last: 9}) {
		t.Fatalf("ProgramLines not forwarded: %+v", cfgSeen.ProgramLines)
	}

	// Without options nothing is forwarded.
	if _, err := prog.Run("{}", RunOptions{}); err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if cfgSeen.Limits.TimeoutMs != nil || cfgSeen.Limits.MaxHeapBytes != nil || cfgSeen.ProgramLines != nil {
		t.Fatalf("expected no limits or program lines, got %+v", cfgSeen)
	}
}

func TestRunBytesNilEncoder(t *testing.T) {
	prog, err := NewProgram("return __input();", "__input")
	if err != nil {
		t.Fatalf("NewProgram failed: %v", err)
	}
	var psErr *IsoJSError
	_, err = prog.RunBytes("{}", nil, RunOptions{})
	if !errors.As(err, &psErr) || psErr.Kind != ErrorInvalidInput || psErr.Reason() != "encoder must not be nil" {
		t.Fatalf("expected InvalidInput for nil encoder, got %v", err)
	}

	sess, err := prog.Session("{}")
	if err != nil {
		t.Fatalf("Session failed: %v", err)
	}
	_, err = sess.RunBytes("{}", nil, RunOptions{})
	if !errors.As(err, &psErr) || psErr.Kind != ErrorInvalidInput || psErr.Reason() != "encoder must not be nil" {
		t.Fatalf("expected InvalidInput for nil encoder in session, got %v", err)
	}
}

func TestProgramSessionInvalidJSON(t *testing.T) {
	prog, err := NewProgram("return __input();", "__input")
	if err != nil {
		t.Fatalf("NewProgram failed: %v", err)
	}
	_, err = prog.Session("{not json")
	var psErr *IsoJSError
	if !errors.As(err, &psErr) || psErr.Kind != ErrorInvalidInput {
		t.Fatalf("expected InvalidInput for malformed session JSON, got %v", err)
	}
	if !strings.HasPrefix(psErr.Reason(), "the session's fields isn't JSON: ") {
		t.Fatalf("unexpected reason: %q", psErr.Reason())
	}
}

func TestRunBytesAndSessionSlotErrors(t *testing.T) {
	prog, err := NewProgram("return __input();", "__input")
	if err != nil {
		t.Fatalf("NewProgram failed: %v", err)
	}
	enc := NewValueEncoder(&testEncoderBackend{
		emitName: "__emit",
		stepFn:   func(core.HostValue) EncodeStep { return &testEncodeStep{} },
	})
	sess, err := prog.Session("{\"shared\":1}")
	if err != nil {
		t.Fatalf("Session failed: %v", err)
	}

	cases := []struct {
		name   string
		input  string
		opts   RunOptions
		reason string
		prefix bool
	}{
		{"timeout zero", "{}", RunOptions{TimeoutMs: u64Ptr(0)}, "timeout_ms must be at least 1", false},
		{"invalid JSON", "{bad json", RunOptions{}, "the input isn't JSON: ", true},
	}
	check := func(t *testing.T, what string, err error, reason string, prefix bool) {
		t.Helper()
		var psErr *IsoJSError
		if !errors.As(err, &psErr) || psErr.Kind != ErrorInvalidInput {
			t.Fatalf("%s: expected InvalidInput, got %v", what, err)
		}
		if prefix && !strings.HasPrefix(psErr.Reason(), reason) || !prefix && psErr.Reason() != reason {
			t.Fatalf("%s: reason = %q, want %q", what, psErr.Reason(), reason)
		}
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := prog.RunBytes(tc.input, enc, tc.opts)
			if out != nil {
				t.Fatalf("Program.RunBytes returned bytes %q on error", out)
			}
			check(t, "Program.RunBytes", err, tc.reason, tc.prefix)

			s, err := sess.Run(tc.input, tc.opts)
			if s != "" {
				t.Fatalf("RunSession.Run returned %q on error", s)
			}
			check(t, "RunSession.Run", err, tc.reason, tc.prefix)

			out, err = sess.RunBytes(tc.input, enc, tc.opts)
			if out != nil {
				t.Fatalf("RunSession.RunBytes returned bytes %q on error", out)
			}
			check(t, "RunSession.RunBytes", err, tc.reason, tc.prefix)
		})
	}

	// A session's per-run input must be a JSON object for RunBytes as well as Run.
	_, err = sess.RunBytes("[1]", enc, RunOptions{})
	check(t, "RunSession.RunBytes non-object", err, "the input must be a JSON object", false)
}

func TestProgramRunExecuteError(t *testing.T) {
	eng := &stubEngine{
		execFn: func(core.Compiled, core.ExecuteConfig) core.Outcome {
			return core.Outcome{Diagnostic: &core.Diagnostic{Kind: core.DiagnosticRuntime, RuntimeKind: "RangeError", Message: "too far"}}
		},
	}
	withStubEngine(t, eng)

	prog, err := NewProgram("fails", "__input")
	if err != nil {
		t.Fatalf("NewProgram failed: %v", err)
	}
	out, err := prog.Run("{}", RunOptions{})
	var psErr *IsoJSError
	if !errors.As(err, &psErr) || psErr.Kind != ErrorRuntime || psErr.RuntimeKind != "RangeError" {
		t.Fatalf("expected RangeError runtime error, got %v", err)
	}
	if out != "" {
		t.Fatalf("expected empty output on error, got %q", out)
	}
}

func TestProgramRunBytesFinishFailureAndFunctionReject(t *testing.T) {
	eng := &stubEngine{
		execFn: func(_ core.Compiled, cfg core.ExecuteConfig) core.Outcome {
			emitFn, _ := findGlobal(cfg.Globals, "__emit")
			if _, err := emitFn.CallFn([]core.HostValue{core.StringValue("x")}, &core.CallContext{}); err != nil {
				return core.Outcome{Diagnostic: diagnose(err)}
			}
			return core.Outcome{Data: core.Data{Value: core.StringValue("done")}}
		},
	}
	withStubEngine(t, eng)

	prog, err := NewProgram("emit-once", "__input")
	if err != nil {
		t.Fatalf("NewProgram failed: %v", err)
	}

	// Finish's failure is mapped through refused.
	finishEnc := NewValueEncoder(&testEncoderBackend{
		emitName: "__emit",
		stepFn: func(core.HostValue) EncodeStep {
			return &testEncodeStep{
				finish: func(core.Data, [][]core.HostValue) ([]byte, *core.Failure) {
					return nil, &core.Failure{Kind: "FinishFailed", Message: "cannot finish"}
				},
			}
		},
	})
	out, err := prog.RunBytes("{}", finishEnc, RunOptions{})
	var psErr *IsoJSError
	if !errors.As(err, &psErr) || psErr.Kind != ErrorRuntime || psErr.RuntimeKind != "FinishFailed" || psErr.Reason() != "cannot finish" {
		t.Fatalf("expected FinishFailed refusal, got %v", err)
	}
	if out != nil {
		t.Fatalf("expected no bytes on finish failure, got %q", out)
	}

	// An emit call's FunctionReject throws a located TypeError naming the argument and emit global.
	funcEnc := NewValueEncoder(&testEncoderBackend{
		emitName: "__emit",
		stepFn: func(core.HostValue) EncodeStep {
			return &testEncodeStep{reject: FunctionReject(1)}
		},
	})
	out, err = prog.RunBytes("{}", funcEnc, RunOptions{})
	if !errors.As(err, &psErr) || psErr.Kind != ErrorRuntime || psErr.RuntimeKind != "TypeError" {
		t.Fatalf("expected TypeError for FunctionReject, got %v", err)
	}
	if want := functionMessage("__emit", 1); !strings.Contains(psErr.Reason(), want) {
		t.Fatalf("reason = %q, want it to contain %q", psErr.Reason(), want)
	}
	if out != nil {
		t.Fatalf("expected no bytes on FunctionReject, got %q", out)
	}
}

func TestSlotReadFallbackOnInvalidText(t *testing.T) {
	// A text slot whose source no longer parses reads as undefined after the first read.
	first := core.StringValue("first")
	text := &slot{text: "{bad", first: &first}
	if v := text.read(); v.Kind != core.KindString || v.Str != "first" {
		t.Fatalf("first read = %+v, want the pre-parsed value", v)
	}
	if v := text.read(); v.Kind != core.KindUndefined {
		t.Fatalf("second read of invalid text = %+v, want undefined", v)
	}

	// A parts slot whose own source no longer parses (or isn't an object) keeps only the shared fields.
	shared := []core.HostField{{Key: "shared", Value: core.NumberValue(1)}}
	for _, src := range []string{"{bad", "[1,2]"} {
		combined := mergeFields(shared, []core.HostField{{Key: "own", Value: core.NumberValue(2)}})
		parts := &slot{sharedFields: shared, text: src, isParts: true, first: &combined}
		if js := (core.Data{Value: parts.read()}).ToJSONString(); js != "{\"shared\":1,\"own\":2}" {
			t.Fatalf("first parts read (%q) = %s, want merged fields", src, js)
		}
		if js := (core.Data{Value: parts.read()}).ToJSONString(); js != "{\"shared\":1}" {
			t.Fatalf("second parts read (%q) = %s, want shared fields only", src, js)
		}
	}
}
