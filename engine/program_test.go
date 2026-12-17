package engine_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// TestEvalProgramCompletionValue checks that EvalProgram returns a program's completion value.
func TestEvalProgramCompletionValue(t *testing.T) {
	sess := engine.NewSession(nil)

	// A program's completion value is its last expression statement.
	val, err := sess.EvalProgram("const x = 20; x * 2 + 2;")
	if err != nil {
		t.Fatalf("EvalProgram failed: %v", err)
	}
	if got := sess.Format(val); got != "42" {
		t.Fatalf("EvalProgram completion = %s, want 42", got)
	}

	// Microtasks settle before the value returns.
	val, err = sess.EvalProgram("let n = 0; Promise.resolve().then(() => { n = 7; }); n;")
	if err != nil {
		t.Fatalf("EvalProgram microtask program failed: %v", err)
	}
	if got := sess.Format(val); got != "0" {
		t.Fatalf("EvalProgram completion = %s, want 0 (value at the end of the script)", got)
	}
}

// TestEvalProgramIsNotREPLRewritten checks that EvalProgram skips the REPL's source rewriting.
func TestEvalProgramIsNotREPLRewritten(t *testing.T) {
	sess := engine.NewSession(nil)

	// The REPL lifts top-level declarations into session globals; a program
	// keeps them local to itself.
	if _, err := sess.Eval("let replVar = 1"); err != nil {
		t.Fatalf("Eval failed: %v", err)
	}
	if _, err := sess.EvalProgram("let progVar = 2;"); err != nil {
		t.Fatalf("EvalProgram failed: %v", err)
	}
	if val, err := sess.Eval("replVar"); err != nil || sess.Format(val) != "1" {
		t.Fatalf("REPL binding = %v, %v, want 1", val, err)
	}
	if _, err := sess.Eval("progVar"); err == nil {
		t.Fatal("EvalProgram leaked a top-level binding into the session")
	}
	for _, name := range sess.VarNames() {
		if name == "progVar" {
			t.Fatal("EvalProgram recorded a REPL variable")
		}
	}

	// The REPL wraps a single line as the expression it returns, so braces are
	// an object literal; in a program they open a block with a label.
	val, err := sess.Eval("{a: 1}")
	if err != nil || sess.Format(val) != "{ a: 1 }" {
		t.Fatalf("Eval({a: 1}) = %s, %v, want the object", sess.Format(val), err)
	}
	val, err = sess.EvalProgram("{a: 1}")
	if err != nil || sess.Format(val) == "{ a: 1 }" {
		t.Fatalf("EvalProgram({a: 1}) = %s, %v, want a block, not an object", sess.Format(val), err)
	}

	// Source that is not a program is a SyntaxError, not rewritten to fit.
	_, err = sess.EvalProgram("let = = 1")
	var jsErr *engine.JSError
	if !errors.As(err, &jsErr) || jsErr.Name != "SyntaxError" {
		t.Fatalf("EvalProgram(bad source) error = %v, want SyntaxError", err)
	}
}

// TestExecuteProgramContextCancel checks that ctx stops ExecuteProgram and leaves the session usable.
func TestExecuteProgramContextCancel(t *testing.T) {
	sess := engine.NewSession(nil)

	// A pure-JS loop stops when the context ends.
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := sess.ExecuteProgram(ctx, "while (true) {}")
	if err == nil {
		t.Fatal("ExecuteProgram returned no error for a cancelled infinite loop")
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("ExecuteProgram took %v to stop", elapsed)
	}

	// The session runs again afterwards.
	val, err := sess.ExecuteProgram(context.Background(), "1 + 1;")
	if err != nil || sess.Format(val) != "2" {
		t.Fatalf("ExecuteProgram after cancel = %v, %v, want 2", val, err)
	}

	// A context that is already done stops the program before it finishes.
	done, cancelDone := context.WithCancel(context.Background())
	cancelDone()
	if _, err := sess.ExecuteProgram(done, "while (true) {}"); err == nil {
		t.Fatal("ExecuteProgram ignored a cancelled context")
	}
}

// TestSessionLimitsApplyPerRun checks that the timeout counts each run, not the session's life.
func TestSessionLimitsApplyPerRun(t *testing.T) {
	// The timeout counts each run, not the session's life.
	timeout := uint64(400)
	sess := engine.NewSessionWithConfig(engine.SessionConfig{Limits: vm.Limits{TimeoutMS: &timeout}})
	time.Sleep(500 * time.Millisecond)
	loop := "let c = 0; for (let i = 0; i < 100000; i++) { c += i; } c;"
	if _, err := sess.Eval(loop); err != nil {
		t.Fatalf("Eval after the session outlived its timeout failed: %v", err)
	}
	if _, err := sess.EvalProgram(loop); err != nil {
		t.Fatalf("EvalProgram after the session outlived its timeout failed: %v", err)
	}

	// A run that outlasts the timeout is stopped with the limit's message.
	for name, start := range map[string]func(*engine.Session) error{
		"Eval":        func(s *engine.Session) error { _, err := s.Eval("while (true) {}"); return err },
		"EvalProgram": func(s *engine.Session) error { _, err := s.EvalProgram("while (true) {}"); return err },
	} {
		fresh := engine.NewSessionWithConfig(engine.SessionConfig{Limits: vm.Limits{TimeoutMS: &timeout}})
		if err := start(fresh); err == nil || !strings.Contains(err.Error(), "timed out") {
			t.Fatalf("%s(while (true)) error = %v, want a timeout", name, err)
		}
	}
}

// TestSessionTimeoutEndsHostWait checks that the timeout ends a run waiting
// on a host call that never settles, as psychoscript's wall-clock deadline
// does, rather than waiting on it forever.
func TestSessionTimeoutEndsHostWait(t *testing.T) {
	// A host call that settles only once its context ends.
	timeout := uint64(100)
	sess := engine.NewSessionWithConfig(engine.SessionConfig{Limits: vm.Limits{TimeoutMS: &timeout}})
	sess.SetGlobal("stall", sess.NewAsyncFunc("stall", func(ctx context.Context, _ []any) (any, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}))

	// The run fails with the timeout well before the test's own bound.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := time.Now()
	_, err := sess.ExecuteProgram(ctx, "await stall();")
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("ExecuteProgram(await stall()) error = %v, want a timeout", err)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("ExecuteProgram(await stall()) took %v, want about the 100ms timeout", took)
	}
}

// TestSessionDefaultLimitsStopHeapGrowth checks that vm.DefaultLimits stops an unbounded allocation.
func TestSessionDefaultLimitsStopHeapGrowth(t *testing.T) {
	limits := vm.DefaultLimits()
	heap := uint64(32 << 20)
	limits.MaxHeapBytes = &heap
	sess := engine.NewSessionWithConfig(engine.SessionConfig{Limits: limits})
	_, err := sess.EvalProgram("const a = []; while (true) { a.push(new Array(100000).fill(1)); }")
	if err == nil || !strings.Contains(err.Error(), "memory limit") {
		t.Fatalf("EvalProgram(unbounded allocation) error = %v, want the memory limit", err)
	}
}
