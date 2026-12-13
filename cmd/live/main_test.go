package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/aperturerobotics/isojs/live"
)

func TestRunExitCodes(t *testing.T) {
	// Verify successful execution returns exit code 0.
	var out, errOut bytes.Buffer
	cfg := live.Config{
		WakeIterations: 2,
		FrameCount:     2,
		FrameRateHz:    1000,
		FrameDots:      4,
		IdleRuns:       2,
		ReceiveTimeout: time.Second,
		Sleep:          func(time.Duration) {},
		Out:            &out,
		ErrOut:         &errOut,
	}
	if code := run(cfg, live.LocalCompiler, &errOut); code != 0 {
		t.Fatalf("run success code = %d, want 0 (stderr=%q)", code, errOut.String())
	}

	// Verify failing compiler returns exit code 1 and logs the error.
	errOut.Reset()
	fail := func(string, string) (live.Program, error) { return nil, errors.New("compile failed") }
	if code := run(cfg, fail, &errOut); code != 1 {
		t.Fatalf("run failure code = %d, want 1", code)
	}
	if !strings.Contains(errOut.String(), "compile failed") {
		t.Fatalf("expected error output, got %q", errOut.String())
	}
}
