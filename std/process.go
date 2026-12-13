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

type pipeResult struct {
	data      []byte
	truncated bool
}

// drainPipe reads r to EOF on its own goroutine and closes r once draining finishes.
func drainPipe(r io.ReadCloser) <-chan pipeResult {
	ch := make(chan pipeResult, 1)
	go func() {
		defer func() { _ = r.Close() }()
		// Read until EOF, retaining at most maxOutputBytes and noting truncation.
		var kept bytes.Buffer
		truncated := false
		buf := make([]byte, 16*1024)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				room := maxOutputBytes - kept.Len()
				if room > 0 {
					take := n
					if take > room {
						take = room
					}
					kept.Write(buf[:take])
				}
				if n > room {
					truncated = true
				}
			}
			if err != nil {
				break
			}
		}
		ch <- pipeResult{data: kept.Bytes(), truncated: truncated}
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

func (e *redactedError) Error() string { return e.msg }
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

	if err := cmd.Start(); err != nil {
		closeAll()
		return execResult{}, err
	}
	// The child holds its own copies of the write ends; close ours so readers see EOF.
	_ = stdoutW.Close()
	_ = stderrW.Close()
	stdoutCh := drainPipe(stdoutR)
	stderrCh := drainPipe(stderrR)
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

	return execResult{
		code:      codePtr,
		signal:    sigPtr,
		stdout:    redactBytes(outRes.data, spec.secrets),
		stderr:    redactBytes(errRes.data, spec.secrets),
		truncated: outRes.truncated || errRes.truncated,
	}, nil
}

// maxExecTimeoutMs is the largest millisecond count whose time.Duration fits in int64.
const maxExecTimeoutMs = math.MaxInt64 / int64(time.Millisecond)

// execTimeout converts a timeoutMs option into a Duration that never wraps negative.
// NaN and +Inf fall back to defaultExecTimeout; negatives become zero.
func execTimeout(millis float64) time.Duration {
	switch {
	case math.IsNaN(millis), math.IsInf(millis, 1):
		return defaultExecTimeout
	case millis <= 0:
		return 0
	case millis >= float64(maxExecTimeoutMs):
		return time.Duration(maxExecTimeoutMs) * time.Millisecond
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

		if stdinBytes, ok := bytesFrom(fieldOf(options, "stdin")); ok {
			revealed, err := reveal(stdinBytes)
			if err != nil {
				return core.Now(core.Undefined(), err)
			}
			spec.stdin = revealed
			spec.hasIn = true
		}

		if fsScope.IsRestricted() {
			if _, err := fsScope.ResolveDir(cwd, spec.cwd); err != nil {
				return core.Now(core.Undefined(), ioError(err, "process.exec"))
			}
		}

		program := validUTF8OrLossy(redactBytes(append([]byte(nil), spec.argv[0]...), spec.secrets))
		handedOff = true
		return runAsync(func() (core.HostValue, error) {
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
