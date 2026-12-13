package mobile

import (
	"errors"
	"testing"

	"github.com/aperturerobotics/isojs/core"
)

func TestIsoJSErrorReasonAndError(t *testing.T) {
	var nilErr *IsoJSError
	if nilErr.Reason() != "" || nilErr.Error() != "" {
		t.Fatal("a nil error has an empty reason and message")
	}

	kinds := []ErrorKind{
		ErrorSyntax, ErrorRuntime, ErrorTimeout, ErrorOutputTooLarge, ErrorMemoryLimitExceeded,
		ErrorInvalidInput, ErrorInvalidState, ErrorSliceBudget, ErrorSnapshot,
	}
	seen := map[ErrorKind]bool{}
	for i, kind := range kinds {
		if int(kind) != i {
			t.Fatalf("kind %d has value %d", i, kind)
		}
		if seen[kind] {
			t.Fatalf("kind %d repeated", kind)
		}
		seen[kind] = true
		e := &IsoJSError{Kind: kind, ReasonText: "went wrong"}
		if e.Reason() != "went wrong" || e.Error() != "went wrong" {
			t.Fatalf("kind %d: Reason %q, Error %q", kind, e.Reason(), e.Error())
		}
		// Only a runtime error prefixes its runtime kind.
		e.RuntimeKind = "TypeError"
		want := "went wrong"
		if kind == ErrorRuntime {
			want = "TypeError: went wrong"
		}
		if e.Error() != want || e.Reason() != "went wrong" {
			t.Fatalf("kind %d with runtime kind: Error %q, want %q", kind, e.Error(), want)
		}
	}

	// It is usable as an error value.
	var err error = &IsoJSError{Kind: ErrorInvalidInput, ReasonText: "bad json"}
	var ps *IsoJSError
	if !errors.As(err, &ps) || ps.Kind != ErrorInvalidInput || err.Error() != "bad json" {
		t.Fatalf("errors.As = %+v", ps)
	}
}

func TestFromDiagnosticNil(t *testing.T) {
	if got := FromDiagnostic(nil, nil, nil); got != nil {
		t.Fatalf("FromDiagnostic(nil) = %+v", got)
	}
}

func TestFromDiagnosticSyntax(t *testing.T) {
	line, col := uint32(3), uint32(9)
	timeout, heap := uint64(100), uint64(1<<20)
	got := FromDiagnostic(&core.Diagnostic{Kind: core.DiagnosticSyntax, RuntimeKind: "ParseError", Message: "unexpected token", Line: &line, Column: &col}, &timeout, &heap)
	if got.Kind != ErrorSyntax || got.ReasonText != "unexpected token" || got.RuntimeKind != "" {
		t.Fatalf("syntax = %+v", got)
	}
	if got.Line == nil || *got.Line != 3 || got.Column == nil || *got.Column != 9 {
		t.Fatalf("syntax location = %v:%v", got.Line, got.Column)
	}
	if got.TimeoutMs != nil || got.MaxHeapBytes != nil {
		t.Fatalf("syntax carries limits: %+v", got)
	}
	if got.Error() != "unexpected token" {
		t.Fatalf("Error() = %q", got.Error())
	}

	// Without a location the fields stay nil.
	got = FromDiagnostic(&core.Diagnostic{Kind: core.DiagnosticSyntax, Message: "x"}, nil, nil)
	if got.Line != nil || got.Column != nil {
		t.Fatalf("syntax without location = %+v", got)
	}
}

func TestFromDiagnosticTimeout(t *testing.T) {
	line := uint32(1)
	timeout := uint64(2500)
	got := FromDiagnostic(&core.Diagnostic{Kind: core.DiagnosticTimeout, Message: "timed out", Line: &line}, &timeout, nil)
	if got.Kind != ErrorTimeout || got.ReasonText != "timed out" || got.TimeoutMs == nil || *got.TimeoutMs != 2500 {
		t.Fatalf("timeout = %+v", got)
	}
	if got.Line != nil || got.Column != nil || got.MaxHeapBytes != nil || got.RuntimeKind != "" {
		t.Fatalf("timeout carries other fields: %+v", got)
	}
	if got := FromDiagnostic(&core.Diagnostic{Kind: core.DiagnosticTimeout, Message: "t"}, nil, nil); got.TimeoutMs != nil {
		t.Fatalf("timeout without limit = %+v", got)
	}
}

func TestFromDiagnosticMemoryLimit(t *testing.T) {
	heap := uint64(4096)
	got := FromDiagnostic(&core.Diagnostic{Kind: core.DiagnosticMemoryLimit, Message: "heap full"}, nil, &heap)
	if got.Kind != ErrorMemoryLimitExceeded || got.ReasonText != "heap full" || got.MaxHeapBytes == nil || *got.MaxHeapBytes != 4096 {
		t.Fatalf("memory = %+v", got)
	}
	if got.TimeoutMs != nil || got.Line != nil || got.RuntimeKind != "" {
		t.Fatalf("memory carries other fields: %+v", got)
	}
}

func TestFromDiagnosticRuntime(t *testing.T) {
	line, col := uint32(7), uint32(2)
	timeout := uint64(10)
	got := FromDiagnostic(&core.Diagnostic{Kind: core.DiagnosticRuntime, RuntimeKind: "ExecutionFailure", Message: "TypeError: boom", Line: &line, Column: &col}, &timeout, nil)
	if got.Kind != ErrorRuntime || got.RuntimeKind != "ExecutionFailure" || got.ReasonText != "TypeError: boom" {
		t.Fatalf("runtime = %+v", got)
	}
	if got.Line == nil || *got.Line != 7 || got.Column == nil || *got.Column != 2 || got.TimeoutMs != nil {
		t.Fatalf("runtime fields = %+v", got)
	}
	if got.Error() != "ExecutionFailure: TypeError: boom" || got.Reason() != "TypeError: boom" {
		t.Fatalf("Error() = %q", got.Error())
	}

	// Without a runtime kind it is a plain Error.
	got = FromDiagnostic(&core.Diagnostic{Kind: core.DiagnosticRuntime, Message: "boom"}, nil, nil)
	if got.Kind != ErrorRuntime || got.RuntimeKind != "Error" || got.Error() != "Error: boom" {
		t.Fatalf("runtime without kind = %+v", got)
	}

	// An unknown diagnostic kind is treated as a runtime failure.
	got = FromDiagnostic(&core.Diagnostic{Kind: core.DiagnosticKind(200), RuntimeKind: "HostKind", Message: "m"}, nil, nil)
	if got.Kind != ErrorRuntime || got.RuntimeKind != "HostKind" {
		t.Fatalf("unknown kind = %+v", got)
	}
}
