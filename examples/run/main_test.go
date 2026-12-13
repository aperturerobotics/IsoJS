package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/core"
)

func TestEcho(t *testing.T) {
	// tools.echo gives its argument's id field.
	tools := Tools()
	fn, ok := tools.Get("echo")
	if !ok || fn.Kind != core.KindFunction {
		t.Fatalf("tools.echo missing: %+v", tools)
	}
	got, err := fn.Func.CallAwait(core.ObjectValue(core.ObjectField{Key: "id", Value: core.StringValue("abc")}))
	if err != nil || got.Kind != core.KindString || got.Str != "abc" {
		t.Fatalf("expected 'abc', got %+v, %v", got, err)
	}

	// Without an id it gives null.
	got, err = fn.Func.CallAwait()
	if err != nil || got.Kind != core.KindNull {
		t.Fatalf("expected null, got %+v, %v", got, err)
	}
}

func TestEchoDirect(t *testing.T) {
	cases := []struct {
		name string
		args []core.HostValue
		want core.HostValue
	}{
		{"no args", nil, core.Null()},
		{"object without id", []core.HostValue{core.ObjectValue(core.ObjectField{Key: "name", Value: core.StringValue("x")})}, core.Null()},
		{"empty object", []core.HostValue{core.ObjectValue()}, core.Null()},
		{"string arg", []core.HostValue{core.StringValue("id")}, core.Null()},
		{"number arg", []core.HostValue{core.NumberValue(7)}, core.Null()},
		{"null arg", []core.HostValue{core.Null()}, core.Null()},
		{"numeric id", []core.HostValue{core.ObjectValue(core.ObjectField{Key: "id", Value: core.NumberValue(42)})}, core.NumberValue(42)},
		{"null id", []core.HostValue{core.ObjectValue(core.ObjectField{Key: "id", Value: core.Null()})}, core.Null()},
		{"only first arg", []core.HostValue{core.ObjectValue(), core.ObjectValue(core.ObjectField{Key: "id", Value: core.StringValue("second")})}, core.Null()},
	}
	for _, c := range cases {
		ret := Echo(c.args)
		got, err := ret.Await()
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got.Kind != c.want.Kind || got.Number != c.want.Number || got.Str != c.want.Str {
			t.Fatalf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestBuildRuntimeExecutes(t *testing.T) {
	v, diag := Execute(BuildRuntime(), "\"done\"")
	if diag != nil {
		t.Fatalf("unexpected diagnostic: %v", diag)
	}
	if v.Kind != core.KindString || v.Str != "done" {
		t.Fatalf("expected 'done', got %+v", v)
	}
}

// echoEngine runs programs of the form `tools.<fn>({ id: "<id>" })` against the run's globals,
// recording the configuration it was given; other sources fail as the given diagnostic.
type echoEngine struct {
	cfg  core.ExecuteConfig
	fail *core.Diagnostic
}

var callPattern = regexp.MustCompile(`^(?:await\s+)?tools\.(\w+)\(\{\s*id:\s*"([^"]*)"\s*\}\);?$`)

func (e *echoEngine) Compile(source string) (core.Compiled, *core.Diagnostic) {
	return core.Compiled{Source: source}, nil
}

func (e *echoEngine) CompileModule(source, name string) (core.CompiledModule, *core.Diagnostic) {
	return core.CompiledModule{Name: name, Source: source}, nil
}

func (e *echoEngine) Execute(compiled core.Compiled, cfg core.ExecuteConfig) core.Outcome {
	e.cfg = cfg
	m := callPattern.FindStringSubmatch(strings.TrimSpace(compiled.Source))
	if m == nil {
		return core.Outcome{Diagnostic: e.fail}
	}
	for _, g := range cfg.Globals {
		if g.Name != "tools" {
			continue
		}
		fn, ok := g.Value.Get(m[1])
		if !ok || fn.Kind != core.KindFunction {
			return core.Outcome{Diagnostic: &core.Diagnostic{Kind: core.DiagnosticRuntime, RuntimeKind: "TypeError", Message: "tools." + m[1] + " is not a function"}}
		}
		v, err := fn.Func.CallAwait(core.ObjectValue(core.ObjectField{Key: "id", Value: core.StringValue(m[2])}))
		if err != nil {
			return core.Outcome{Diagnostic: &core.Diagnostic{Kind: core.DiagnosticRuntime, Message: err.Error()}}
		}
		return core.Outcome{Data: core.Data{Value: v}}
	}
	return core.Outcome{Diagnostic: &core.Diagnostic{Kind: core.DiagnosticRuntime, RuntimeKind: "ReferenceError", Message: "tools is not defined"}}
}

func TestBuildRuntimeCallsEcho(t *testing.T) {
	engine := &echoEngine{}
	v, diag := Execute(BuildRuntime().WithEngine(engine), `tools.echo({ id: "xyz" })`)
	if diag != nil {
		t.Fatalf("unexpected diagnostic: %v", diag)
	}
	if v.Kind != core.KindString || v.Str != "xyz" {
		t.Fatalf("expected 'xyz', got %+v", v)
	}
	// The run gets exactly the tools global and the 2-second timeout.
	if len(engine.cfg.Globals) != 1 || engine.cfg.Globals[0].Name != "tools" {
		t.Fatalf("globals = %+v", engine.cfg.Globals)
	}
	if engine.cfg.Limits.TimeoutMs == nil || *engine.cfg.Limits.TimeoutMs != 2000 || engine.cfg.Limits.MaxHeapBytes != nil {
		t.Fatalf("limits = %+v", engine.cfg.Limits)
	}

	// Awaited, the same; a missing tool is the engine's runtime diagnostic.
	if v, diag := Execute(BuildRuntime().WithEngine(engine), `await tools.echo({ id: "" });`); diag != nil || v.Kind != core.KindString || v.Str != "" {
		t.Fatalf("awaited echo = %+v, %v", v, diag)
	}
	if _, diag := Execute(BuildRuntime().WithEngine(engine), `tools.nope({ id: "x" })`); diag == nil || diag.RuntimeKind != "TypeError" {
		t.Fatalf("missing tool = %+v", diag)
	}

	// Repeated runs on one runtime each get the tools global.
	rt := BuildRuntime().WithEngine(engine)
	Execute(rt, `tools.echo({ id: "a" })`)
	first := engine.cfg.Globals[0].Value
	Execute(rt, `tools.echo({ id: "b" })`)
	if engine.cfg.Globals[0].Value.Kind != core.KindObject || first.Kind != core.KindObject {
		t.Fatal("tools is not an object")
	}
}

func TestExecuteSyntaxError(t *testing.T) {
	v, diag := Execute(BuildRuntime(), `tools.echo({ id: "xyz" )`)
	if diag == nil {
		t.Fatalf("expected a diagnostic, got %+v", v)
	}
	if diag.Kind != core.DiagnosticSyntax || diag.Message == "" || diag.Line == nil {
		t.Fatalf("diagnostic = %+v", diag)
	}
	if v.Kind != core.KindUndefined {
		t.Fatalf("value with a syntax error = %+v", v)
	}
	if _, diag := Execute(BuildRuntime(), `"unterminated`); diag == nil || diag.Kind != core.DiagnosticSyntax {
		t.Fatalf("unterminated string = %+v", diag)
	}
}

func TestExecuteRuntimeError(t *testing.T) {
	// A host function that fails gives a runtime diagnostic with the failure's kind.
	rt := core.NewRuntime().WithGlobals(func(*core.Run) []core.NamedGlobal {
		return []core.NamedGlobal{{Name: "fail", Value: core.FunctionValue(func([]core.HostValue, *core.CallContext) (core.HostValue, error) {
			return core.Undefined(), core.Failure{Kind: "TypeError", Message: "boom"}
		})}}
	})
	v, diag := Execute(rt, "fail()")
	if diag == nil || diag.Kind != core.DiagnosticRuntime || diag.RuntimeKind != "TypeError" || diag.Message != "boom" {
		t.Fatalf("diagnostic = %+v", diag)
	}
	if v.Kind != core.KindUndefined {
		t.Fatalf("value with a runtime error = %+v", v)
	}

	// The engine's runtime diagnostic is passed through unchanged.
	want := &core.Diagnostic{Kind: core.DiagnosticRuntime, RuntimeKind: "ExecutionFailure", Message: "Error: nope"}
	if _, diag := Execute(BuildRuntime().WithEngine(&echoEngine{fail: want}), `throw new Error("nope")`); diag != want {
		t.Fatalf("diagnostic = %+v", diag)
	}
}

// runMain runs main with args, giving what it printed to stdout.
func runMain(t *testing.T, args ...string) string {
	t.Helper()
	oldArgs, oldStdout := os.Args, os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Args = append([]string{"run"}, args...)
	os.Stdout = w
	defer func() { os.Args, os.Stdout = oldArgs, oldStdout }()
	done := make(chan string)
	go func() {
		var buf bytes.Buffer
		_, _ = io.Copy(&buf, r)
		done <- buf.String()
	}()
	main()
	_ = w.Close()
	return <-done
}

func writeProgram(t *testing.T, source string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "program.js")
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMainPrintsOutcome(t *testing.T) {
	if out := runMain(t, writeProgram(t, `"done"`)); out != "ok: \"done\"\n" {
		t.Fatalf("output = %q", out)
	}
	if out := runMain(t, writeProgram(t, "null")); out != "ok: null\n" {
		t.Fatalf("output = %q", out)
	}
	if out := runMain(t, writeProgram(t, "tools.echo({ id: 1 )")); !strings.HasPrefix(out, "error: ") {
		t.Fatalf("output = %q", out)
	}
}

// TestMainExits checks the paths that exit, in a child process running this test binary.
func TestMainExits(t *testing.T) {
	if os.Getenv("RUN_MAIN_CHILD") == "1" {
		os.Args = append([]string{"run"}, strings.Fields(os.Getenv("RUN_MAIN_ARGS"))...)
		main()
		return
	}
	cases := []struct {
		args   string
		stderr string
	}{
		{"", "usage: run <program.js>"},
		{filepath.Join(t.TempDir(), "missing.js"), "readable program: "},
	}
	for _, c := range cases {
		cmd := exec.Command(os.Args[0], "-test.run=^TestMainExits$")
		cmd.Env = append(os.Environ(), "RUN_MAIN_CHILD=1", "RUN_MAIN_ARGS="+c.args)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		err := cmd.Run()
		exitErr, ok := err.(*exec.ExitError)
		if !ok || exitErr.ExitCode() != 1 {
			t.Fatalf("args %q: err = %v, stderr = %q", c.args, err, stderr.String())
		}
		if !strings.Contains(stderr.String(), c.stderr) {
			t.Fatalf("args %q: stderr = %q", c.args, stderr.String())
		}
	}
}
