//go:build unix

package std

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/aperturerobotics/isojs/core"
)

const testShell = "/bin/sh"

func argv(items ...string) core.HostValue {
	out := make([]core.HostValue, len(items))
	for i, s := range items {
		out[i] = core.StringValue(s)
	}
	return core.ArrayValue(out)
}

func newProcessNamespace(t *testing.T) (core.HostValue, string, *MemorySecrets) {
	t.Helper()
	dir := t.TempDir()
	secrets := NewMemorySecrets()
	return ProcessNamespace(dir, secrets, UnrestrictedFs()), dir, secrets
}

// execResultFields unpacks a successful exec result.
type execOut struct {
	code, signal   core.HostValue
	stdout, stderr string
	truncated      bool
}

func runExec(t *testing.T, ns core.HostValue, args ...core.HostValue) execOut {
	t.Helper()
	v, err := callNs(t, ns, "exec", args...)
	if err != nil {
		t.Fatalf("exec failed: %v", err)
	}
	if v.Kind != core.KindObject {
		t.Fatalf("exec result is not an object: %+v", v)
	}
	get := func(k string) core.HostValue {
		f, ok := v.Field(k)
		if !ok {
			t.Fatalf("exec result missing %q", k)
		}
		return f
	}
	return execOut{
		code:      get("code"),
		signal:    get("signal"),
		stdout:    get("stdout").Str,
		stderr:    get("stderr").Str,
		truncated: get("truncated").Bool,
	}
}

func expectCode(t *testing.T, out execOut, code int) {
	t.Helper()
	if out.code.Kind != core.KindNumber || out.code.Number != float64(code) {
		t.Fatalf("code = %+v, want %d (stderr %q)", out.code, code, out.stderr)
	}
	if out.signal.Kind != core.KindNull {
		t.Fatalf("signal = %+v, want null", out.signal)
	}
}

func TestProcessExecBasic(t *testing.T) {
	ns, _, _ := newProcessNamespace(t)
	out := runExec(t, ns, argv(testShell, "-c", "printf '%s|%s' \"$1\" \"$2\"; printf 'oops' >&2", "sh", "a b", "c"))
	expectCode(t, out, 0)
	if out.stdout != "a b|c" || out.stderr != "oops" || out.truncated {
		t.Fatalf("unexpected output %+v", out)
	}
}

func TestProcessExecExitCode(t *testing.T) {
	ns, _, _ := newProcessNamespace(t)
	out := runExec(t, ns, argv(testShell, "-c", "echo partial; exit 7"))
	expectCode(t, out, 7)
	if out.stdout != "partial\n" {
		t.Fatalf("stdout = %q", out.stdout)
	}
}

func TestProcessExecSignal(t *testing.T) {
	ns, _, _ := newProcessNamespace(t)
	out := runExec(t, ns, argv(testShell, "-c", "kill -TERM $$"))
	if out.code.Kind != core.KindNull {
		t.Fatalf("code = %+v, want null for a signaled process", out.code)
	}
	if out.signal.Kind != core.KindNumber || out.signal.Number != float64(syscall.SIGTERM) {
		t.Fatalf("signal = %+v, want %d", out.signal, syscall.SIGTERM)
	}
}

func TestProcessExecIsolatedEnv(t *testing.T) {
	t.Setenv("PSY_PARENT_ONLY", "leaked")
	ns, _, _ := newProcessNamespace(t)

	env := objectOf(
		fieldPair("FOO", str("bar")),
		fieldPair("EMPTY", str("")),
	)
	out := runExec(t, ns, argv("/usr/bin/env"), objectOf(fieldPair("env", env)))
	expectCode(t, out, 0)
	if strings.Contains(out.stdout, "PSY_PARENT_ONLY") || strings.Contains(out.stdout, "leaked") {
		t.Fatalf("parent environment leaked into child: %q", out.stdout)
	}
	lines := strings.Split(strings.TrimSpace(out.stdout), "\n")
	got := map[string]bool{}
	for _, l := range lines {
		got[l] = true
	}
	if !got["FOO=bar"] || !got["EMPTY="] {
		t.Fatalf("child env missing explicit entries: %q", out.stdout)
	}

	// Without an env option the child sees no variables from the parent at all.
	out = runExec(t, ns, argv("/usr/bin/env"))
	if strings.Contains(out.stdout, "PSY_PARENT_ONLY") || strings.Contains(out.stdout, "PATH=") {
		t.Fatalf("child inherited parent env: %q", out.stdout)
	}
}

func TestProcessExecCwd(t *testing.T) {
	ns, dir, _ := newProcessNamespace(t)
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	canon := func(p string) string {
		t.Helper()
		r, err := filepath.EvalSymlinks(p)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}

	// Default cwd is the namespace cwd.
	out := runExec(t, ns, argv("/bin/pwd", "-P"))
	if strings.TrimSpace(out.stdout) != canon(dir) {
		t.Fatalf("default cwd = %q, want %q", out.stdout, canon(dir))
	}
	// Relative cwd is joined with the namespace cwd.
	out = runExec(t, ns, argv("/bin/pwd", "-P"), objectOf(fieldPair("cwd", str("sub"))))
	if strings.TrimSpace(out.stdout) != canon(sub) {
		t.Fatalf("relative cwd = %q, want %q", out.stdout, canon(sub))
	}
	// Absolute cwd is used as-is.
	out = runExec(t, ns, argv("/bin/pwd", "-P"), objectOf(fieldPair("cwd", str(sub))))
	if strings.TrimSpace(out.stdout) != canon(sub) {
		t.Fatalf("absolute cwd = %q, want %q", out.stdout, canon(sub))
	}

	// A missing cwd fails to start.
	_, err := callNs(t, ns, "exec", argv("/bin/pwd"), objectOf(fieldPair("cwd", str("nope"))))
	if err == nil {
		t.Fatal("expected error for missing cwd")
	}
	expectThrown(t, err, "NotFound", "process.exec")
}

func TestProcessExecStdin(t *testing.T) {
	ns, _, _ := newProcessNamespace(t)
	out := runExec(t, ns, argv("/bin/cat"), objectOf(fieldPair("stdin", str("from string"))))
	expectCode(t, out, 0)
	if out.stdout != "from string" {
		t.Fatalf("string stdin = %q", out.stdout)
	}

	out = runExec(t, ns, argv("/bin/cat"), objectOf(fieldPair("stdin", core.BytesValue([]byte("from bytes\n")))))
	if out.stdout != "from bytes\n" {
		t.Fatalf("bytes stdin = %q", out.stdout)
	}

	// Without stdin the child reads EOF immediately rather than hanging.
	out = runExec(t, ns, argv("/bin/cat"), objectOf(fieldPair("timeoutMs", core.NumberValue(10_000))))
	if out.stdout != "" {
		t.Fatalf("no-stdin cat = %q", out.stdout)
	}
}

func TestProcessExecStdinIgnoredByChild(t *testing.T) {
	// The child exits without reading a large stdin payload; the writer goroutine must
	// not race with zeroing the spec after runProcess returns.
	ns, _, _ := newProcessNamespace(t)
	big := bytes.Repeat([]byte("x"), 1<<20)
	for i := 0; i < 3; i++ {
		out := runExec(t, ns, argv("/usr/bin/true"), objectOf(fieldPair("stdin", core.BytesValue(big))))
		expectCode(t, out, 0)
	}
}

func TestProcessExecSecrets(t *testing.T) {
	ns, _, secrets := newProcessNamespace(t)
	argSecret := secrets.Seal([]byte("arg-s3cret"))
	envSecret := secrets.Seal([]byte("env-s3cret"))
	inSecret := secrets.Seal([]byte("stdin-s3cret"))

	script := "printf '%s\\n' \"$1\"; printf '%s\\n' \"$SECRET\"; cat; printf '%s %s' \"$1\" \"$SECRET\" >&2; " +
		"[ \"$1\" = arg-s3cret ] && [ \"$SECRET\" = env-s3cret ] || exit 9"
	out := runExec(t, ns,
		argv(testShell, "-c", script, "sh", "pre-"+argSecret),
		objectOf(
			fieldPair("env", objectOf(fieldPair("SECRET", str(envSecret)))),
			fieldPair("stdin", str("in:"+inSecret)),
		),
	)
	// The argument had a prefix so the equality check fails: exit 9 proves the child
	// saw the revealed value rather than the handle.
	expectCode(t, out, 9)
	for _, plain := range []string{"arg-s3cret", "env-s3cret", "stdin-s3cret"} {
		if strings.Contains(out.stdout, plain) || strings.Contains(out.stderr, plain) {
			t.Fatalf("plaintext %q leaked: stdout=%q stderr=%q", plain, out.stdout, out.stderr)
		}
	}
	wantOut := "pre-[secret]\n[secret]\nin:[secret]"
	if out.stdout != wantOut {
		t.Fatalf("stdout = %q, want %q", out.stdout, wantOut)
	}
	if out.stderr != "pre-[secret] [secret]" {
		t.Fatalf("stderr = %q", out.stderr)
	}

	// With exact values the child's own comparison succeeds.
	out = runExec(t, ns,
		argv(testShell, "-c", script, "sh", argSecret),
		objectOf(fieldPair("env", objectOf(fieldPair("SECRET", str(envSecret))))),
	)
	expectCode(t, out, 0)

	// A secret in the program path is redacted from error messages.
	progSecret := secrets.Seal([]byte("prog-s3cret"))
	_, err := callNs(t, ns, "exec", argv("/nonexistent-dir/"+progSecret))
	if err == nil {
		t.Fatal("expected failure for a missing program")
	}
	_, msg := thrownKind(t, err)
	if strings.Contains(msg, "prog-s3cret") || !strings.Contains(msg, "[secret]") {
		t.Fatalf("error message not redacted: %q", msg)
	}

	// Unknown handles are TypeErrors.
	bad := strings.Replace(argSecret, "_0__", "_999__", 1)
	_, err = callNs(t, ns, "exec", argv(testShell, bad))
	expectThrown(t, err, "TypeError", "")
	_, err = callNs(t, ns, "exec", argv(testShell), objectOf(fieldPair("env", objectOf(fieldPair("X", str(bad))))))
	expectThrown(t, err, "TypeError", "")
	_, err = callNs(t, ns, "exec", argv(testShell), objectOf(fieldPair("stdin", str(bad))))
	expectThrown(t, err, "TypeError", "")
}

func TestProcessExecTimeout(t *testing.T) {
	ns, _, secrets := newProcessNamespace(t)
	start := time.Now()
	_, err := callNs(t, ns, "exec", argv(testShell, "-c", "exec sleep 30"), objectOf(fieldPair("timeoutMs", core.NumberValue(50))))
	expectThrown(t, err, "TimeoutError", testShell)
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("timeout took %v", elapsed)
	}

	// The timeout message redacts a secret program path too.
	handle := secrets.Seal([]byte(testShell))
	_, err = callNs(t, ns, "exec", argv(handle, "-c", "exec sleep 30"), objectOf(fieldPair("timeoutMs", core.NumberValue(50))))
	_, msg := thrownKind(t, err)
	if strings.Contains(msg, testShell) || !strings.Contains(msg, "[secret]") {
		t.Fatalf("timeout message not redacted: %q", msg)
	}
}

func TestProcessExecTimeoutOptionEdgeCases(t *testing.T) {
	ns, _, _ := newProcessNamespace(t)
	// Huge, infinite, and NaN timeouts must not wrap negative and time out instantly.
	for _, ms := range []float64{1e300, float64(math.MaxInt64), math.Inf(1), math.NaN()} {
		out := runExec(t, ns, argv(testShell, "-c", "echo ok"), objectOf(fieldPair("timeoutMs", core.NumberValue(ms))))
		expectCode(t, out, 0)
		if out.stdout != "ok\n" {
			t.Fatalf("timeoutMs=%v stdout = %q", ms, out.stdout)
		}
	}
}

func TestExecTimeout(t *testing.T) {
	maxDur := time.Duration(maxExecTimeoutMs) * time.Millisecond
	cases := []struct {
		in   float64
		want time.Duration
	}{
		{math.NaN(), defaultExecTimeout},
		{math.Inf(1), defaultExecTimeout},
		{math.Inf(-1), 0},
		{-5, 0},
		{0, 0},
		{1.7, time.Millisecond},
		{250, 250 * time.Millisecond},
		{float64(maxExecTimeoutMs), maxDur},
		{1e300, maxDur},
	}
	for _, tc := range cases {
		got := execTimeout(tc.in)
		if got != tc.want {
			t.Fatalf("execTimeout(%v) = %v, want %v", tc.in, got, tc.want)
		}
		if got < 0 {
			t.Fatalf("execTimeout(%v) wrapped negative", tc.in)
		}
	}
}

func TestProcessExecTruncatesOutput(t *testing.T) {
	ns, _, _ := newProcessNamespace(t)
	out := runExec(t, ns, argv("/usr/bin/head", "-c", "5000000", "/dev/zero"))
	expectCode(t, out, 0)
	if !out.truncated || len(out.stdout) != maxOutputBytes {
		t.Fatalf("truncated=%v len=%d, want true and %d", out.truncated, len(out.stdout), maxOutputBytes)
	}
}

func TestProcessExecConcurrent(t *testing.T) {
	// Parallel runs each collect their complete output; exercised under -race this
	// covers the pipe draining versus cmd.Wait interaction.
	ns, _, _ := newProcessNamespace(t)
	var wg sync.WaitGroup
	errs := make(chan string, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, err := ns.Field("exec")
			if !err {
				errs <- "missing exec"
				return
			}
			res, callErr := v.Call([]core.HostValue{argv(testShell, "-c", "i=0; while [ $i -lt 200 ]; do echo line$i; echo e$i >&2; i=$((i+1)); done")}, &core.CallContext{})
			if callErr != nil {
				errs <- callErr.Error()
				return
			}
			stdout, _ := res.Field("stdout")
			stderr, _ := res.Field("stderr")
			if n := strings.Count(stdout.Str, "\n"); n != 200 || !strings.HasSuffix(stdout.Str, "line199\n") {
				errs <- "incomplete stdout"
			}
			if n := strings.Count(stderr.Str, "\n"); n != 200 {
				errs <- "incomplete stderr"
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatal(e)
	}
}

func TestProcessExecValidation(t *testing.T) {
	ns, _, _ := newProcessNamespace(t)
	cases := []struct {
		name     string
		args     []core.HostValue
		contains string
	}{
		{"missing argv", nil, "array of strings"},
		{"non-array argv", []core.HostValue{str(testShell)}, "array of strings"},
		{"empty argv", []core.HostValue{argv()}, "the program, then its arguments"},
		{"non-string arg", []core.HostValue{core.ArrayValue([]core.HostValue{str(testShell), core.NumberValue(1)})}, "array of strings"},
		{"NUL in program", []core.HostValue{argv("/bin/s\x00h")}, "NUL"},
		{"NUL in arg", []core.HostValue{argv(testShell, "a\x00b")}, "NUL"},
		{"empty env name", []core.HostValue{argv(testShell), objectOf(fieldPair("env", objectOf(fieldPair("", str("v")))))}, "environment variable name"},
		{"env name with =", []core.HostValue{argv(testShell), objectOf(fieldPair("env", objectOf(fieldPair("A=B", str("v")))))}, "environment variable name"},
		{"env name with NUL", []core.HostValue{argv(testShell), objectOf(fieldPair("env", objectOf(fieldPair("A\x00B", str("v")))))}, "environment variable name"},
		{"non-string env value", []core.HostValue{argv(testShell), objectOf(fieldPair("env", objectOf(fieldPair("N", core.NumberValue(1)))))}, "environment value N"},
		{"NUL in env value", []core.HostValue{argv(testShell), objectOf(fieldPair("env", objectOf(fieldPair("N", str("a\x00b")))))}, "NUL"},
	}
	for _, tc := range cases {
		fn, _ := ns.Field("exec")
		ret := fn.Func.Call(tc.args...)
		if !ret.Immediate {
			t.Fatalf("%s: validation errors should be reported synchronously", tc.name)
		}
		_, err := ret.Await()
		if err == nil {
			t.Fatalf("%s: expected TypeError", tc.name)
		}
		kind, msg := thrownKind(t, err)
		if kind != "TypeError" || !strings.Contains(msg, tc.contains) {
			t.Fatalf("%s: got %s %q, want TypeError containing %q", tc.name, kind, msg, tc.contains)
		}
	}
}

func TestProcessExecRestrictedCwd(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	outside := filepath.Join(base, "outside")
	for _, d := range []string{filepath.Join(root, "sub"), outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	ns := ProcessNamespace(root, NewMemorySecrets(), RootsFs(root))

	// Inside the root is allowed.
	out := runExec(t, ns, argv("/bin/pwd"), objectOf(fieldPair("cwd", str("sub"))))
	expectCode(t, out, 0)
	out = runExec(t, ns, argv("/bin/pwd"))
	expectCode(t, out, 0)

	for _, cwd := range []string{"..", "../outside", outside, "escape"} {
		fn, _ := ns.Field("exec")
		ret := fn.Func.Call(argv("/bin/pwd"), objectOf(fieldPair("cwd", str(cwd))))
		if !ret.Immediate {
			t.Fatalf("cwd %q: scope denial should be synchronous", cwd)
		}
		_, err := ret.Await()
		expectThrown(t, err, "PermissionDenied", "process.exec")
	}
}

func TestProcessExecMissingProgram(t *testing.T) {
	ns, dir, _ := newProcessNamespace(t)
	_, err := callNs(t, ns, "exec", argv(filepath.Join(dir, "does-not-exist")))
	expectThrown(t, err, "NotFound", "process.exec")
}

func TestRedactBytesAndZeroSpec(t *testing.T) {
	got := redactBytes([]byte("a-tok-b-tok"), [][]byte{nil, []byte("tok")})
	if string(got) != "a-[secret]-b-[secret]" {
		t.Fatalf("redactBytes = %q", got)
	}
	spec := execSpec{
		argv:    [][]byte{[]byte("p"), []byte("arg")},
		env:     []envEntry{{name: "K", value: []byte("v")}},
		stdin:   []byte("in"),
		secrets: [][]byte{[]byte("s")},
	}
	zeroSpec(&spec)
	for _, b := range [][]byte{spec.argv[0], spec.argv[1], spec.env[0].value, spec.stdin, spec.secrets[0]} {
		if bytes.ContainsFunc(b, func(r rune) bool { return r != 0 }) {
			t.Fatalf("zeroSpec left %q", b)
		}
	}
	if _, err := runProcess(execSpec{}); err == nil {
		t.Fatal("runProcess with empty argv should fail")
	}
}

func TestRedactCappedStraddlingSecret(t *testing.T) {
	// A secret straddling the cap is redacted whole, a benign near-match is kept, and a secret
	// starting at the cap leaves no marker.
	needles := [][]byte{[]byte("sk_live_0123456789")}
	cases := []struct {
		raw  string
		cut  drainCut
		want string
	}{
		{"0123456789sk_live_0123456789trailing", cutBeyondBuffer, "0123456789[secret]"},
		{"0123456789012sk_nope_extra_bytes_here", cutBeyondBuffer, "0123456789012sk_"},
		{"0123456789abcdefsk_live_0123456789", cutWithinLookahead, "0123456789abcdef"},
	}
	for _, c := range cases {
		if got := redactCapped([]byte(c.raw), 16, c.cut, needles); string(got) != c.want {
			t.Errorf("redactCapped(%q) = %q, want %q", c.raw, got, c.want)
		}
	}

	// Secrets longer than the lookahead are cut off by the backstop, merged with earlier matches,
	// and matched at their longest periodic border.
	backstop := []struct {
		raw     string
		limit   int
		needles []string
		want    string
	}{
		{"01234567890123ABCDEF", 16, []string{"ABCDEFGHIJ", "XYZ"}, "01234567890123[secret]"},
		{"01234567890ABCDEFGHI", 16, []string{"DEFG", "ABCDEFGHIJK"}, "01234567890[secret]"},
		{"xxxABABABAB", 10, []string{"ABABACDEF"}, "xxxABAB[secret]"},
	}
	for _, c := range backstop {
		var ns [][]byte
		for _, n := range c.needles {
			ns = append(ns, []byte(n))
		}
		if got := redactCapped([]byte(c.raw), c.limit, cutBeyondBuffer, ns); string(got) != c.want {
			t.Errorf("redactCapped(%q, %v) = %q, want %q", c.raw, c.needles, got, c.want)
		}
	}
}

func TestProcessExecRedactsSecretSplitAcrossTruncation(t *testing.T) {
	// A secret printed across the 4 MiB cap on stdout or stderr never leaks its prefix.
	secret := []byte("sk_live_0123456789abcdef")
	pad := maxOutputBytes - 8
	for _, cmd := range []string{
		"head -c " + strconv.Itoa(pad) + " /dev/zero | tr '\\0' 'x'; printf %s \"$SECRET\"",
		"(head -c " + strconv.Itoa(pad) + " /dev/zero | tr '\\0' 'x'; printf %s \"$SECRET\") >&2",
	} {
		res, err := runProcess(execSpec{
			argv:    [][]byte{[]byte(testShell), []byte("-c"), []byte(cmd)},
			env:     []envEntry{{name: "PATH", value: []byte("/usr/bin:/bin")}, {name: "SECRET", value: bytes.Clone(secret)}},
			cwd:     t.TempDir(),
			timeout: 10 * time.Second,
			secrets: [][]byte{bytes.Clone(secret)},
		})
		if err != nil {
			t.Fatalf("runProcess(%q): %v", cmd, err)
		}
		out := res.stdout
		if strings.HasSuffix(cmd, ">&2") {
			out = res.stderr
		}
		if !res.truncated || len(out) != pad+len(redactedMarker) || !bytes.HasSuffix(out, redactedMarker) {
			t.Fatalf("%q: truncated=%v len=%d tail=%q", cmd, res.truncated, len(out), out[max(len(out)-32, 0):])
		}
	}
}
