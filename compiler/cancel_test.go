package compiler

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"
)

// largeModule returns an ES module of n units, each with the declarations,
// closures, loops and classes that a bundled plugin repeats.
func largeModule(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, `import { dep%[1]d } from "./dep%[1]d.js";
export const c%[1]d = %[1]d;
export function f%[1]d(a, { b, d = [a, 1] }) {
	var total = 0;
	for (let i = 0; i < a.length; i++) { total += a[i] * c%[1]d; if (total > 10) { var early = total; } }
	try { return d.map((x) => x + b + total); } catch (e) { return dep%[1]d("failed " + e); }
}
export class K%[1]d { constructor(v) { this.v = v; } get twice() { return this.v * 2; } }
`, i)
	}
	return b.String()
}

// probeContext is a context that ends at the look numbered end, or never when
// end is zero, and records which pass each look came from.
type probeContext struct {
	context.Context
	// end is the look from which on Err reports a cancellation.
	end int
	// looks counts the calls of Err.
	looks int
	// passes counts the looks by the receiver type or function that ran.
	passes map[string]int
}

// newProbeContext returns a probeContext that ends at look end.
func newProbeContext(t *testing.T, end int) *probeContext {
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	return &probeContext{Context: ctx, end: end, passes: map[string]int{}}
}

// passNames are the frames that identify a pass of the compiler.
var passNames = []string{"(*scanner)", "(*parser)", "(*depthCheck)", "(*earlyChecker)", "(*analyzer)", "(*bytecodeCompiler)"}

// Err counts the look and the pass it came from.
func (c *probeContext) Err() error {
	// Name the innermost pass on the stack.
	c.looks++
	pcs := make([]uintptr, 32)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(2, pcs)])
	for named := false; !named; {
		f, more := frames.Next()
		for _, name := range passNames {
			if strings.Contains(f.Function, name) {
				c.passes[name]++
				named = true
				break
			}
		}
		if !more {
			break
		}
	}

	// End at the chosen look.
	if c.end > 0 && c.looks >= c.end {
		return context.Canceled
	}
	return nil
}

// checkCanceled fails t unless a compile returned nothing but want.
func checkCanceled(t *testing.T, prog *Program, err *CompileError, want error) {
	t.Helper()
	if prog != nil || err == nil {
		t.Fatalf("canceled compile = %v, %v, want an error only", prog != nil, err)
	}
	if err.Kind != DiagnosticCanceled || !errors.Is(err, want) {
		t.Fatalf("canceled compile = %v %q, want Canceled wrapping %v", err.Kind, err.Message, want)
	}
}

// TestCompileESModuleContextStopsInEveryPass cancels a compile at many points,
// and checks that every pass looks at the context and that the first look after
// the cancellation is the last.
func TestCompileESModuleContextStopsInEveryPass(t *testing.T) {
	// Count the looks of a whole compile, which its context does not change.
	src := largeModule(400)
	whole := newProbeContext(t, 0)
	got, err := CompileESModuleContext(whole, src, false, NewStrings())
	if err != nil {
		t.Fatal(err)
	}
	want, err := CompileESModule(src, false, NewStrings())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Protos) != len(want.Protos) || len(got.Protos[0].Code) != len(want.Protos[0].Code) {
		t.Fatalf("compile under a context made %d prototypes, want %d", len(got.Protos), len(want.Protos))
	}
	for _, name := range passNames {
		if whole.passes[name] == 0 {
			t.Errorf("%s never looks at the context: %v", name, whole.passes)
		}
	}

	// Cancel at points spread over the compile.
	for i := range 40 {
		ctx := newProbeContext(t, 1+i*(whole.looks-1)/39)
		prog, err := CompileESModuleContext(ctx, src, false, NewStrings())
		checkCanceled(t, prog, err, context.Canceled)
		if ctx.looks != ctx.end {
			t.Fatalf("compile canceled at look %d went on to look %d", ctx.end, ctx.looks)
		}
	}
}

// TestCompileESModuleContextStopsPromptly cancels the compile of a large module
// from another goroutine and checks that it returns at once.
func TestCompileESModuleContextStopsPromptly(t *testing.T) {
	// Cancel once the compile is on its way.
	src := largeModule(60000)
	ctx, cancel := context.WithCancel(t.Context())
	canceled := make(chan time.Time, 1)
	timer := time.AfterFunc(50*time.Millisecond, func() {
		canceled <- time.Now()
		cancel()
	})
	defer timer.Stop()
	prog, err := CompileESModuleContext(ctx, src, false, NewStrings())
	returned := time.Now()
	checkCanceled(t, prog, err, context.Canceled)

	// The whole compile takes seconds.
	if late := returned.Sub(<-canceled); late > 500*time.Millisecond {
		t.Errorf("compile returned %v after its context was canceled", late)
	}
}

// TestCompileESModuleContextEnded checks a context that ended before the
// compile, even of a source too small to reach a check.
func TestCompileESModuleContextEnded(t *testing.T) {
	ctx, cancel := context.WithDeadline(t.Context(), time.Unix(0, 0))
	defer cancel()
	prog, err := CompileESModuleContext(ctx, "export const x = 1;", false, NewStrings())
	checkCanceled(t, prog, err, context.DeadlineExceeded)
}

// TestCompileContextNil checks that a nil context never ends a compile.
func TestCompileContextNil(t *testing.T) {
	var none context.Context
	if _, err := CompileContext(none, "1 + 1", NewStrings(), Options{}); err != nil {
		t.Fatal(err)
	}
	if names, err := TopLevelNamesContext(none, "let a, b;"); err != nil || len(names) != 2 {
		t.Fatalf("names = %v, %v, want a and b", names, err)
	}
}

// TestREPLParsesStopWithContext cancels the two parses a REPL makes before it
// compiles, at the start, midway and at the last look, and checks that each
// returns the context's error there, and its usual result when never canceled.
func TestREPLParsesStopWithContext(t *testing.T) {
	src := strings.Repeat("let { a, b: [c] } = f(1, 2);\n", 2000) + "a + c"
	for name, parse := range map[string]func(context.Context) (bool, error){
		"TopLevelNames": func(ctx context.Context) (bool, error) {
			names, err := TopLevelNamesContext(ctx, src)
			return len(names) == 2, err
		},
		"TrailingExprSpan": func(ctx context.Context) (bool, error) {
			sp, ok, err := TrailingExprSpanContext(ctx, src)
			return ok && src[sp.Start:sp.End] == "a + c", err
		},
	} {
		t.Run(name, func(t *testing.T) {
			// Count the looks of a whole parse.
			whole := newProbeContext(t, 0)
			if found, err := parse(whole); err != nil || !found {
				t.Fatalf("whole parse = %v, %v", found, err)
			}
			if whole.passes["(*parser)"] < 3 {
				t.Fatalf("the parser looked at the context %d times", whole.passes["(*parser)"])
			}

			// The first look after the cancellation is the last.
			for _, end := range []int{1, whole.looks / 2, whole.looks} {
				ctx := newProbeContext(t, end)
				if found, err := parse(ctx); found || !errors.Is(err, context.Canceled) {
					t.Fatalf("parse canceled at look %d = %v, %v", end, found, err)
				}
				if ctx.looks != end {
					t.Fatalf("parse canceled at look %d went on to look %d", end, ctx.looks)
				}
			}
		})
	}
}

// BenchmarkCompileCancelCheck measures what the checks cost a whole compile.
func BenchmarkCompileCancelCheck(b *testing.B) {
	src := largeModule(4000)
	ctx, cancel := context.WithCancel(b.Context())
	defer cancel()
	for name, ctx := range map[string]context.Context{"background": context.Background(), "cancelable": ctx} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if _, err := CompileESModuleContext(ctx, src, false, NewStrings()); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
