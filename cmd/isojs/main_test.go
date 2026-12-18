package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// runCLI runs the command with args and stdin, returning its status and output.
func runCLI(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(args, strings.NewReader(stdin), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

// TestDefaultLimitsStopRunaways checks that the default limits bound a loop and an allocation.
func TestDefaultLimitsStopRunaways(t *testing.T) {
	// An infinite loop stops at the timeout instead of hanging.
	start := time.Now()
	code, _, stderr := runCLI(t, "", "-timeout-ms", "300", "-e", "while (true) {}")
	if code != 1 || !strings.Contains(stderr, "timed out") {
		t.Fatalf("infinite loop: code %d, stderr %q, want 1 and a timeout", code, stderr)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("infinite loop took %v to stop", elapsed)
	}

	// Unbounded allocation stops at the default heap cap, which a flag can lower.
	alloc := "const a = []; while (true) { a.push(new Array(100000).fill(1)); }"
	code, _, stderr = runCLI(t, "", "-max-heap", "32", "-e", alloc)
	if code != 1 || !strings.Contains(stderr, "memory limit") {
		t.Fatalf("allocation with -max-heap: code %d, stderr %q, want 1 and the memory limit", code, stderr)
	}
	code, _, stderr = runCLI(t, "", "-e", alloc)
	if code != 1 || !strings.Contains(stderr, "memory limit") {
		t.Fatalf("allocation with default limits: code %d, stderr %q, want 1 and the memory limit", code, stderr)
	}

	// The step cap flag bounds a loop too.
	code, _, stderr = runCLI(t, "", "-max-steps", "10000", "-timeout-ms", "0", "-e", "while (true) {}")
	if code != 1 || !strings.Contains(stderr, "steps") {
		t.Fatalf("loop with -max-steps: code %d, stderr %q, want 1 and the step limit", code, stderr)
	}
}

// TestLimitsFromFlags checks the mapping from flag values to limits.
func TestLimitsFromFlags(t *testing.T) {
	l := limitsFromFlags(0, 0, 0)
	if l.TimeoutMS != nil || l.MaxHeapBytes != nil || l.MaxSteps != nil {
		t.Fatalf("zero flags set limits: %+v", l)
	}
	l = limitsFromFlags(5, 2, 9)
	if *l.TimeoutMS != 5 || *l.MaxHeapBytes != 2<<20 || *l.MaxSteps != 9 {
		t.Fatalf("limits = %d, %d, %d, want 5, 2MiB, 9", *l.TimeoutMS, *l.MaxHeapBytes, *l.MaxSteps)
	}
}

// TestREPLRecoversFromLimit checks that a limit stop resets the REPL session and the next line runs.
func TestREPLRecoversFromLimit(t *testing.T) {
	code, stdout, stderr := runCLI(t, "while (true) {}\n6 * 7\n", "-timeout-ms", "200")
	if code != 0 {
		t.Fatalf("REPL code %d, stderr %q", code, stderr)
	}
	if !strings.Contains(stderr, "timed out") || !strings.Contains(stderr, "Session reset") {
		t.Fatalf("REPL stderr %q, want the timeout and a reset", stderr)
	}
	if !strings.Contains(stdout, "42") {
		t.Fatalf("REPL stdout %q, want 42 from the line after the limit", stdout)
	}
}

// TestFileRunsAsProgram checks that a file argument runs as a standard program.
func TestFileRunsAsProgram(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "p.js")
	if err := os.WriteFile(path, []byte("{a: 1}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := runCLI(t, "", path)
	if code != 0 || strings.Contains(stdout, "a: 1") {
		t.Fatalf("file: code %d, stdout %q, stderr %q, want a block, not an object", code, stdout, stderr)
	}
	code, stdout, _ = runCLI(t, "", "-e", "{a: 1}")
	if code != 0 || !strings.Contains(stdout, "a: 1") {
		t.Fatalf("-e: code %d, stdout %q, want the object", code, stdout)
	}
}

// TestCollectFlagReclaimsGarbage checks that -collect lets a program file
// make more short lived objects than the live object limit, which a run
// without it stops at.
func TestCollectFlagReclaimsGarbage(t *testing.T) {
	// Write a program that drops each object it makes.
	path := filepath.Join(t.TempDir(), "garbage.js")
	src := "let n = 0\nfor (let i = 0; i < 2500000; i++) { const o = [i]; n += o[0] & 1 }\nconsole.log(n)\n"
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}

	// Without the flag every object counts as live; with it the run finishes.
	code, _, stderr := runCLI(t, "", "-timeout-ms", "0", path)
	if code != 1 || !strings.Contains(stderr, "object limit") {
		t.Fatalf("without -collect: code %d, stderr %q, want 1 and the object limit", code, stderr)
	}
	code, stdout, stderr := runCLI(t, "", "-timeout-ms", "0", "-collect", path)
	if code != 0 || strings.TrimSpace(stdout) != "1250000" {
		t.Fatalf("with -collect: code %d, stdout %q, stderr %q, want 0 and 1250000", code, stdout, stderr)
	}
}
