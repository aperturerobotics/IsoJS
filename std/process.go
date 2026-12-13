package std

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/aperturerobotics/isojs/core"
)

const (
	// defaultExecTimeout is the maximum time a command runs unless timeoutMs is set.
	defaultExecTimeout = time.Hour
	// maxOutputBytes caps each output stream (stdout and stderr).
	maxOutputBytes = 4 * 1024 * 1024
)

var redactedMarker = []byte("[secret]")

type execSpec struct {
	argv    [][]byte
	env     []envEntry
	cwd     string
	stdin   []byte
	hasIn   bool
	timeout time.Duration
	secrets [][]byte
}

type envEntry struct {
	name  string
	value []byte
}

type execResult struct {
	code      *int
	signal    *int
	stdout    []byte
	stderr    []byte
	truncated bool
	timedOut  bool
}

// maxLookaheadBytes is how far past maxOutputBytes a drained stream is kept so a secret straddling the cap is
// still found whole and redacted before the output is trimmed to the cap.
const maxLookaheadBytes = 64 * 1024

// drainCut says how much of a stream the drain kept.
type drainCut uint8

const (
	// cutWhole means the stream fit within maxOutputBytes.
	cutWhole drainCut = iota
	// cutWithinLookahead means the stream passed maxOutputBytes but fit within the cap plus the lookahead.
	cutWithinLookahead
	// cutBeyondBuffer means the stream passed the cap plus the lookahead, so a secret may be cut off mid-match.
	cutBeyondBuffer
)

// pipeResult is what drainPipe kept of one output stream.
type pipeResult struct {
	// data holds up to maxOutputBytes plus the lookahead; the caller zeroes it once redacted.
	data []byte
	// cut says whether and how far the stream ran past maxOutputBytes.
	cut drainCut
}

// drainPipe reads r to EOF on its own goroutine, keeping up to maxOutputBytes plus lookahead bytes, and closes r
// once draining finishes.
func drainPipe(r io.ReadCloser, lookahead int) <-chan pipeResult {
	ch := make(chan pipeResult, 1)
	go func() {
		// Close the read end once draining finishes.
		defer func() { _ = r.Close() }()

		// Read until EOF, retaining at most the cap plus the lookahead and counting every byte read.
		limit := maxOutputBytes + lookahead
		var kept []byte
		total := 0
		buf := make([]byte, 16*1024)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				kept = append(kept, buf[:min(n, limit-len(kept))]...)
				total += n
			}
			if err != nil {
				break
			}
		}
		zeroBytes(buf)

		// Classify how far the stream ran past the cap.
		cut := cutWhole
		switch {
		case total > limit:
			cut = cutBeyondBuffer
		case total > maxOutputBytes:
			cut = cutWithinLookahead
		}
		ch <- pipeResult{data: kept, cut: cut}
		close(ch)
	}()
	return ch
}

// redactBytes replaces every occurrence of any non-empty secret with "[secret]".
func redactBytes(output []byte, secrets [][]byte) []byte {
	for _, secret := range secrets {
		if len(secret) == 0 {
			continue
		}
		output = bytes.ReplaceAll(output, secret, redactedMarker)
	}
	return output
}

// secretRange is a half-open byte range of output that holds a secret.
type secretRange struct {
	// start is the first byte of the secret.
	start int
	// end is one past the last byte of the secret.
	end int
}

// findSecrets returns the byte ranges of every occurrence of each non-empty secret in output, sorted and merged so
// overlapping or touching matches become one range.
func findSecrets(output []byte, secrets [][]byte) []secretRange {
	// Collect each secret's non-overlapping occurrences.
	var ranges []secretRange
	for _, secret := range secrets {
		if len(secret) == 0 {
			continue
		}
		for at := 0; ; {
			i := bytes.Index(output[at:], secret)
			if i < 0 {
				break
			}
			ranges = append(ranges, secretRange{start: at + i, end: at + i + len(secret)})
			at += i + len(secret)
		}
	}

	// Sort by start and merge overlaps.
	slices.SortFunc(ranges, func(a, b secretRange) int { return a.start - b.start })
	merged := ranges[:0]
	for _, r := range ranges {
		if n := len(merged); n > 0 && r.start <= merged[n-1].end {
			merged[n-1].end = max(merged[n-1].end, r.end)
			continue
		}
		merged = append(merged, r)
	}
	return merged
}

// longestPrefixSuffix returns the length of the longest prefix of needle that is a suffix of tail, in O(len(tail))
// time with the KMP prefix function. Callers guarantee len(tail) < len(needle).
func longestPrefixSuffix(tail, needle []byte) int {
	// Build the prefix function of the needle prefix as long as the tail.
	pattern := needle[:len(tail)]
	if len(pattern) == 0 {
		return 0
	}
	pi := make([]int, len(pattern))
	k := 0
	for i := 1; i < len(pattern); i++ {
		for k > 0 && pattern[k] != pattern[i] {
			k = pi[k-1]
		}
		if pattern[k] == pattern[i] {
			k++
		}
		pi[i] = k
	}

	// Run the tail through the automaton; the final state is the matched prefix length.
	matched := 0
	for _, c := range tail {
		for matched > 0 && pattern[matched] != c {
			matched = pi[matched-1]
		}
		if pattern[matched] == c {
			matched++
		}
	}
	return matched
}

// redactCapped redacts secrets from a drained stream and trims it to limit visible bytes. output may hold lookahead
// bytes past limit so a secret straddling the limit is matched whole and replaced before trimming. When the stream
// ran beyond the buffer, a trailing prefix of a secret longer than the lookahead is redacted too, so no part of a
// secret leaks across the cut whatever its length.
func redactCapped(output []byte, limit int, cut drainCut, secrets [][]byte) []byte {
	// Find whole secrets that start inside the visible bytes.
	visible := min(len(output), limit)
	ranges := findSecrets(output, secrets)
	ranges = slices.DeleteFunc(ranges, func(r secretRange) bool { return r.start >= visible })

	// Past the buffer, find the earliest trailing secret prefix longer than the lookahead and fold it into the ranges.
	if cut == cutBeyondBuffer {
		lookahead := len(output) - visible
		partial := -1
		for _, secret := range secrets {
			maxTail := len(secret) - 1
			if maxTail <= lookahead {
				continue
			}
			first := max(len(output)-maxTail, 0)
			if partial >= 0 && first >= partial {
				continue
			}
			if matched := longestPrefixSuffix(output[first:], secret); matched > lookahead {
				start := len(output) - matched
				if partial < 0 || start < partial {
					partial = start
				}
			}
		}
		if partial >= 0 {
			for n := len(ranges); n > 0 && partial <= ranges[n-1].end; n = len(ranges) {
				partial = min(partial, ranges[n-1].start)
				ranges = ranges[:n-1]
			}
			ranges = append(ranges, secretRange{start: partial, end: len(output)})
		}
	}

	// Copy the visible bytes with each range replaced by the marker.
	out := make([]byte, 0, visible)
	at := 0
	for _, r := range ranges {
		out = append(out, output[at:r.start]...)
		out = append(out, redactedMarker...)
		at = min(r.end, visible)
	}
	return append(out, output[at:visible]...)
}

func zeroSpec(spec *execSpec) {
	// Zero revealed argument, environment, stdin, and secret buffers once execution finishes.
	for _, arg := range spec.argv {
		zeroBytes(arg)
	}
	for _, e := range spec.env {
		zeroBytes(e.value)
	}
	zeroBytes(spec.stdin)
	for _, s := range spec.secrets {
		zeroBytes(s)
	}
}

// redactedError hides secret bytes in an underlying error's message while keeping
// errors.Is/As working against the original error.
type redactedError struct {
	msg string
	err error
}

// Error returns the redacted message.
func (e *redactedError) Error() string { return e.msg }

// Unwrap returns the original error.
func (e *redactedError) Unwrap() error { return e.err }

func runProcess(spec execSpec) (result execResult, err error) {
	// Zero all revealed secrets on exit and validate the command vector. Deferred calls
	// run last-in first-out, so errors are redacted before the secrets are zeroed.
	defer zeroSpec(&spec)
	defer func() {
		if err != nil {
			err = &redactedError{msg: string(redactBytes([]byte(err.Error()), spec.secrets)), err: err}
		}
	}()
	if len(spec.argv) == 0 {
		return execResult{}, errors.New("the command is empty")
	}

	// Build an isolated command with only the explicitly provided environment variables.
	args := make([]string, len(spec.argv)-1)
	for i, a := range spec.argv[1:] {
		args[i] = string(a)
	}
	cmd := exec.Command(string(spec.argv[0]), args...)
	cmd.Dir = spec.cwd
	cmd.Env = make([]string, 0, len(spec.env))
	for _, e := range spec.env {
		cmd.Env = append(cmd.Env, e.name+"="+string(e.value))
	}

	// Use our own os.Pipe pairs rather than cmd.StdoutPipe/StderrPipe: cmd.Wait closes
	// those readers concurrently with draining, which races and can lose output.
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		return execResult{}, err
	}
	stderrR, stderrW, err := os.Pipe()
	if err != nil {
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		return execResult{}, err
	}
	closeAll := func() {
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		_ = stderrR.Close()
		_ = stderrW.Close()
	}

	// Point the command's output at the pipes and open its stdin pipe when it has
	// input.
	cmd.Stdout = stdoutW
	cmd.Stderr = stderrW
	var stdinPipe io.WriteCloser
	if spec.hasIn {
		stdinPipe, err = cmd.StdinPipe()
		if err != nil {
			closeAll()
			return execResult{}, err
		}
	}

	// Keep enough past the output cap to match the longest secret whole, up to maxLookaheadBytes.
	lookahead := 0
	for _, secret := range spec.secrets {
		lookahead = max(lookahead, len(secret)-1)
	}
	lookahead = min(lookahead, maxLookaheadBytes)

	// Start the command and drain both output streams.
	if err := cmd.Start(); err != nil {
		closeAll()
		return execResult{}, err
	}

	// The child holds its own copies of the write ends; close ours so readers see EOF.
	_ = stdoutW.Close()
	_ = stderrW.Close()
	stdoutCh := drainPipe(stdoutR, lookahead)
	stderrCh := drainPipe(stderrR, lookahead)
	if stdinPipe != nil {
		// Write from a private copy: the deferred zeroSpec clears spec.stdin when
		// runProcess returns, which may happen before this goroutine finishes.
		input := append([]byte(nil), spec.stdin...)
		go func() {
			defer zeroBytes(input)
			_, _ = stdinPipe.Write(input)
			_ = stdinPipe.Close()
		}()
	}

	// Wait for process exit or timeout, killing the child if the deadline elapses.
	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()
	deadline := time.Now().Add(spec.timeout)
	timer := time.NewTimer(spec.timeout)
	defer timer.Stop()

	// Take the exit result, or kill the child when the timeout fires.
	var waitErr error
	select {
	case waitErr = <-waitCh:
	case <-timer.C:
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-waitCh
		return execResult{timedOut: true}, nil
	}

	// Drain stdout and stderr within the remaining timeout budget.
	collect := func(ch <-chan pipeResult) (pipeResult, bool) {
		// Wait for the result until the deadline, taking a result that is already
		// there once time is up.
		remaining := time.Until(deadline)
		if remaining <= 0 {
			select {
			case res := <-ch:
				return res, true
			default:
				return pipeResult{}, false
			}
		}
		t := time.NewTimer(remaining)
		defer t.Stop()
		select {
		case res := <-ch:
			return res, true
		case <-t.C:
			return pipeResult{}, false
		}
	}
	outRes, okOut := collect(stdoutCh)
	errRes, okErr := collect(stderrCh)
	if !okOut || !okErr {
		return execResult{timedOut: true}, nil
	}

	// Extract exit code and POSIX signal if terminated by a signal.
	var codePtr, sigPtr *int
	if waitErr == nil {
		zero := 0
		codePtr = &zero
	} else if exitErr, ok := waitErr.(*exec.ExitError); ok {
		if status, ok := exitErr.Sys().(syscall.WaitStatus); ok {
			if status.Signaled() {
				sig := int(status.Signal())
				sigPtr = &sig
			} else {
				c := status.ExitStatus()
				codePtr = &c
			}
		} else {
			c := exitErr.ExitCode()
			codePtr = &c
		}
	} else {
		return execResult{}, waitErr
	}

	// Redact secrets before trimming each stream to the cap, then zero the raw drained bytes.
	result = execResult{
		code:      codePtr,
		signal:    sigPtr,
		stdout:    redactCapped(outRes.data, maxOutputBytes, outRes.cut, spec.secrets),
		stderr:    redactCapped(errRes.data, maxOutputBytes, errRes.cut, spec.secrets),
		truncated: outRes.cut != cutWhole || errRes.cut != cutWhole,
	}
	zeroBytes(outRes.data)
	zeroBytes(errRes.data)
	return result, nil
}

// maxTimeoutMs is the largest millisecond count whose time.Duration fits in int64.
const maxTimeoutMs = math.MaxInt64 / int64(time.Millisecond)

// execTimeout converts a timeoutMs option into a Duration that never wraps negative.
// NaN and +Inf fall back to defaultExecTimeout; negatives become zero.
func execTimeout(millis float64) time.Duration {
	if math.IsNaN(millis) || math.IsInf(millis, 1) {
		return defaultExecTimeout
	}
	return timeoutDuration(millis)
}

// timeoutDuration converts a timeoutMs option to a Duration, mapping NaN and
// negatives to zero and saturating at maxTimeoutMs. The bound is checked in
// float64 because Go leaves the int conversion of an out of range float to the
// platform, which wraps a huge timeout negative.
func timeoutDuration(millis float64) time.Duration {
	switch {
	case !(millis > 0):
		return 0
	case millis >= float64(maxTimeoutMs):
		return time.Duration(maxTimeoutMs) * time.Millisecond
	default:
		return time.Duration(int64(millis)) * time.Millisecond
	}
}

// ProcessNamespace constructs the host "process" namespace with exec(argv, options).
func ProcessNamespace(cwd string, secrets Secrets, fsScope FsScope) core.HostValue {
	execFn := core.NewAsyncHostFunction(func(args []core.HostValue) core.Returned {
		// Parse options, reveal secrets in argv/env/stdin, and validate against NUL bytes and scope.
		options := argAt(args, 1)
		runDir := cwd
		if dir, ok := textFrom(fieldOf(options, "cwd")); ok {
			if filepath.IsAbs(dir) {
				runDir = dir
			} else {
				runDir = filepath.Join(cwd, dir)
			}
		}
		timeout := defaultExecTimeout
		if millis, ok := numberFrom(fieldOf(options, "timeoutMs")); ok {
			timeout = execTimeout(millis)
		}

		// Collect the options in a spec, and clear its secrets unless the spec is
		// handed off.
		spec := execSpec{
			cwd:     runDir,
			timeout: timeout,
		}
		handedOff := false
		defer func() {
			if !handedOff {
				zeroSpec(&spec)
			}
		}()
		reveal := func(data []byte) ([]byte, error) {
			rev, err := secrets.Reveal(data)
			if err != nil {
				return nil, typeError(err.Error())
			}
			spec.secrets = append(spec.secrets, rev.Secrets...)
			return rev.Bytes, nil
		}

		// Reveal each argument of the command, refusing NUL bytes.
		for _, item := range itemsOf(argAt(args, 0)) {
			argText, ok := textFrom(&item)
			if !ok {
				return core.Now(core.Undefined(), typeError("process.exec takes the command as an array of strings"))
			}
			revealed, err := reveal([]byte(argText))
			if err != nil {
				return core.Now(core.Undefined(), err)
			}
			if bytes.IndexByte(revealed, 0) >= 0 {
				return core.Now(core.Undefined(), typeError("a command argument cannot contain a NUL byte"))
			}
			spec.argv = append(spec.argv, revealed)
		}
		if len(spec.argv) == 0 {
			return core.Now(core.Undefined(), typeError("process.exec takes the command as an array of strings: the program, then its arguments"))
		}

		// Reveal each environment variable, refusing bad names and NUL bytes.
		for _, entry := range entriesOf(fieldOf(options, "env")) {
			if entry.Key == "" || strings.Contains(entry.Key, "=") || strings.IndexByte(entry.Key, 0) >= 0 {
				return core.Now(core.Undefined(), typeError("an environment variable name is non-empty and has no '=' or NUL"))
			}
			valText, ok := textFrom(&entry.Value)
			if !ok {
				return core.Now(core.Undefined(), typeError(fmt.Sprintf("the environment value %s is a string", entry.Key)))
			}
			revealed, err := reveal([]byte(valText))
			if err != nil {
				return core.Now(core.Undefined(), err)
			}
			if bytes.IndexByte(revealed, 0) >= 0 {
				return core.Now(core.Undefined(), typeError("an environment variable value cannot contain a NUL byte"))
			}
			spec.env = append(spec.env, envEntry{name: entry.Key, value: revealed})
		}

		// Reveal the stdin bytes, if given.
		if stdinBytes, ok := bytesFrom(fieldOf(options, "stdin")); ok {
			revealed, err := reveal(stdinBytes)
			if err != nil {
				return core.Now(core.Undefined(), err)
			}
			spec.stdin = revealed
			spec.hasIn = true
		}

		// Check the working directory against the scope when the scope is
		// restricted.
		if fsScope.IsRestricted() {
			if _, err := fsScope.ResolveDir(cwd, spec.cwd); err != nil {
				return core.Now(core.Undefined(), ioError(err, "process.exec"))
			}
		}

		// Keep a redacted program name for errors and hand the spec to the
		// asynchronous run.
		program := validUTF8OrLossy(redactBytes(append([]byte(nil), spec.argv[0]...), spec.secrets))
		handedOff = true
		return runAsync(func() (core.HostValue, error) {
			// Run the process and fail when it cannot start or runs past its
			// timeout.
			ran, err := runProcess(spec)
			if err != nil {
				return core.Undefined(), ioError(err, fmt.Sprintf("process.exec %s", program))
			}
			if ran.timedOut {
				return core.Undefined(), thrownError("TimeoutError", fmt.Sprintf("%s ran past its timeout and was stopped", program))
			}
			optionalInt := func(p *int) core.HostValue {
				if p == nil {
					return core.Null()
				}
				return core.NumberValue(float64(*p))
			}
			return objectOf(
				fieldPair("code", optionalInt(ran.code)),
				fieldPair("signal", optionalInt(ran.signal)),
				fieldPair("stdout", core.StringValue(validUTF8OrLossy(ran.stdout))),
				fieldPair("stderr", core.StringValue(validUTF8OrLossy(ran.stderr))),
				fieldPair("truncated", core.BoolValue(ran.truncated)),
			), nil
		})
	})

	return objectOf(fieldPair("exec", core.FuncValue(execFn)))
}
