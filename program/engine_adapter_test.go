package program

import (
	"slices"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

func TestDefaultRuntimeExecutesRealJS(t *testing.T) {
	// Default NewRuntime compiles and runs real JavaScript through engine+vm.
	rt := NewRuntime(RuntimeSetup{})
	out, err := NewProgram(rt, Code{Source: `console.log("hi"); 20 + 22`}, nil).Run()
	if err != nil || out.Err != nil {
		t.Fatalf("Run() = %+v, %v", out, err)
	}
	if out.Value != float64(42) {
		t.Fatalf("Run().Value = %#v, want 42", out.Value)
	}
	if !slices.Equal(out.Logs, []string{"hi"}) {
		t.Fatalf("Run().Logs = %v, want [hi]", out.Logs)
	}

	// TypeScript source is erased and executed on the same real VM.
	tsOut, err := NewProgram(rt, Code{Source: `const x: number = 40; return x + 2;`, TypeScript: true}, nil).Run()
	if err != nil || tsOut.Err != nil {
		t.Fatalf("TypeScript Run() = %+v, %v", tsOut, err)
	}
	if tsOut.Value != float64(42) {
		t.Fatalf("TypeScript Run().Value = %#v, want 42", tsOut.Value)
	}

	// Syntax errors surface as DiagnosticCompileError before execution.
	badOut, err := NewProgram(rt, Code{Source: `function (`}, nil).Run()
	if err != nil || badOut.Err == nil || badOut.Err.Kind != DiagnosticCompileError {
		t.Fatalf("syntax error Run() = %+v, %v", badOut, err)
	}

	// Runtime throws surface as DiagnosticExecutionFailure.
	throwOut, err := NewProgram(rt, Code{Source: `throw new TypeError("boom")`}, nil).Run()
	if err != nil || throwOut.Err == nil || !strings.Contains(throwOut.Err.Message, "boom") {
		t.Fatalf("throw Run() = %+v, %v", throwOut, err)
	}
}

func TestDefaultRuntimeSessionSnapshotRoundTrip(t *testing.T) {
	// SaveSession and RestoreSession persist real JS variables via engine.Session snapshots.
	rt := NewRuntime(RuntimeSetup{})
	sess := NewSession(rt, Code{Source: `let total = 10; function add(n) { total += n; return total; }`}, nil)
	defer sess.Close()

	if out := sess.DriveSession(nil); out.Err != nil {
		t.Fatalf("initial DriveSession() = %+v", out)
	}
	if out := sess.DriveSession(func(v *VM) {
		val, err := v.EngineSession.Eval("add(5)")
		if err != nil {
			v.Outcome = &Outcome{Err: &Diagnostic{Kind: DiagnosticExecutionFailure, Message: err.Error()}}
			return
		}
		v.Outcome = &Outcome{Value: engine.VMToGo(v.EngineSession.VM(), val)}
	}); out.Err != nil || out.Value != float64(15) {
		t.Fatalf("DriveSession(add(5)) = %+v", out)
	}

	snap, err := sess.SaveSession()
	if err != nil || !snap.Header.IsSession || len(snap.Data) == 0 {
		t.Fatalf("SaveSession() = header=%+v bytes=%d err=%v", snap.Header, len(snap.Data), err)
	}

	restored, err := RestoreSession(rt, &snap)
	if err != nil {
		t.Fatalf("RestoreSession() error = %v", err)
	}
	defer restored.Close()

	out := restored.DriveSession(func(v *VM) {
		val, err := v.EngineSession.Eval("add(27)")
		if err != nil {
			v.Outcome = &Outcome{Err: &Diagnostic{Kind: DiagnosticExecutionFailure, Message: err.Error()}}
			return
		}
		v.Outcome = &Outcome{Value: engine.VMToGo(v.EngineSession.VM(), val)}
	})
	if out.Err != nil || out.Value != float64(42) {
		t.Fatalf("restored DriveSession(add(27)) = %+v, want 42", out)
	}
}

func TestEvalTypeScriptRootsReturnAcrossRunJobsUnderStressGC(t *testing.T) {
	// TypeScript entry promise must stay rooted while allocating microtasks run under StressCollect(true).
	logs := &engineLogBuffer{}
	sess := engine.NewSessionWithConfig(engine.SessionConfig{
		Stdout: logs,
		Stderr: logs,
		Limits: vm.Limits{Collect: true},
	})
	sess.VM().StressCollect(true)

	src := `
		Promise.resolve().then(() => {
			for (let i: number = 0; i < 300; i++) {
				({ tmp: "s" + i });
			}
		});
		const out: { tag: string; n: number } = { tag: "ts-ok", n: 42 };
		return out;
	`
	val, err := evalTypeScript(sess, src)
	if err != nil {
		t.Fatalf("evalTypeScript() error = %v", err)
	}
	if _, gcErr := sess.VM().CollectStats(); gcErr != nil {
		t.Fatalf("CollectStats() error = %v", gcErr)
	}
	got, ok := engine.VMToGo(sess.VM(), val).(map[string]any)
	if !ok || got["tag"] != "ts-ok" || got["n"] != float64(42) {
		t.Fatalf("evalTypeScript() = %#v, want {tag:ts-ok n:42}", got)
	}
}

func TestSnapshotBytesRoundTripAndPerformRoundTrip(t *testing.T) {
	// Serializing via snapshotToBytes -> snapshotFromBytes -> RestoreSession must preserve JS state.
	rt := NewRuntime(RuntimeSetup{})
	sess := NewSession(rt, Code{Source: `let count = 7; function next() { count += 3; return count; }`}, nil)
	defer sess.Close()

	if out := sess.DriveSession(nil); out.Err != nil {
		t.Fatalf("initial DriveSession() = %+v", out)
	}
	snap, err := sess.SaveSession()
	if err != nil {
		t.Fatalf("SaveSession() error = %v", err)
	}

	// Simulate external persistence by round-tripping through raw bytes into a brand-new Snapshot.
	raw := rt.snapshotToBytes(&snap)
	decoded, err := rt.snapshotFromBytes(raw, snap.Header)
	if err != nil {
		t.Fatalf("snapshotFromBytes() error = %v", err)
	}
	restored, err := RestoreSession(rt, &decoded)
	if err != nil {
		t.Fatalf("RestoreSession(decoded) error = %v", err)
	}
	defer restored.Close()

	out := restored.DriveSession(func(v *VM) {
		val, err := v.EngineSession.Eval("next()")
		if err != nil {
			v.Outcome = &Outcome{Err: &Diagnostic{Kind: DiagnosticExecutionFailure, Message: err.Error()}}
			return
		}
		v.Outcome = &Outcome{Value: engine.VMToGo(v.EngineSession.VM(), val)}
	})
	if out.Err != nil || out.Value != float64(10) {
		t.Fatalf("restored next() = %+v, want 10", out)
	}

	// performRoundTrip on an engine-backed Program swaps in a restored VM carrying the same JS state.
	restored.performRoundTrip(restored.running, decoded, nil, 0)
	if restored.SessionVM().Fatal != nil {
		t.Fatalf("performRoundTrip() set Fatal = %+v", restored.SessionVM().Fatal)
	}
	afterRT := restored.DriveSession(func(v *VM) {
		val, err := v.EngineSession.Eval("next()")
		if err != nil {
			v.Outcome = &Outcome{Err: &Diagnostic{Kind: DiagnosticExecutionFailure, Message: err.Error()}}
			return
		}
		v.Outcome = &Outcome{Value: engine.VMToGo(v.EngineSession.VM(), val)}
	})
	if afterRT.Err != nil || afterRT.Value != float64(10) {
		t.Fatalf("after performRoundTrip next() = %+v, want 10", afterRT)
	}

	// Corrupt snapshot bytes carrying the ISOJSNAP header must fail with *SnapshotError.
	corrupt := Snapshot{Header: snap.Header, Data: []byte("ISOJSNAPcorrupt-payload")}
	if _, err := RestoreSession(rt, &corrupt); err == nil {
		t.Fatal("RestoreSession(corrupt) succeeded, want SnapshotError")
	}
}
