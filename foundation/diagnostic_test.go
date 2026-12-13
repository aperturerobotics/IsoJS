package foundation

import (
	"strings"
	"testing"
)

func u64Ptr(v uint64) *uint64 { return &v }
func intPtr(v int) *int       { return &v }

func TestLimitsSourceLimitAndValidate(t *testing.T) {
	// Default limits are valid and return DefaultMaxSourceBytes.
	var def Limits
	if got := def.SourceLimit(); got != DefaultMaxSourceBytes {
		t.Fatalf("default SourceLimit() = %d, want %d", got, DefaultMaxSourceBytes)
	}
	if err := def.Validate(); err != nil {
		t.Fatalf("default Limits.Validate() = %v, want nil", err)
	}
	if def.Clock != ClockWall {
		t.Fatalf("default Clock = %v, want ClockWall", def.Clock)
	}

	// Explicit valid limits pass validation.
	valid := Limits{
		TimeoutMs:      u64Ptr(1),
		MaxOutputBytes: intPtr(1024),
		MaxHeapBytes:   u64Ptr(1),
		MaxValueDepth:  intPtr(MaxValueDepthLimit),
		MaxSourceBytes: intPtr(128),
		Clock:          ClockThreadCPU,
		SliceMs:        u64Ptr(50),
		MaxSteps:       u64Ptr(1),
	}
	if got := valid.SourceLimit(); got != 128 {
		t.Fatalf("custom SourceLimit() = %d, want 128", got)
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid Limits.Validate() = %v, want nil", err)
	}

	// Each invalid limit triggers its specific validation error.
	cases := []struct {
		name    string
		limits  Limits
		wantSub string
	}{
		{"zero timeout", Limits{TimeoutMs: u64Ptr(0)}, "timeoutMs"},
		{"zero heap", Limits{MaxHeapBytes: u64Ptr(0)}, "maxHeapBytes"},
		{"zero depth", Limits{MaxValueDepth: intPtr(0)}, "maxValueDepth"},
		{"excessive depth", Limits{MaxValueDepth: intPtr(MaxValueDepthLimit + 1)}, "maxValueDepth"},
		{"zero source", Limits{MaxSourceBytes: intPtr(0)}, "max_source_bytes"},
		{"zero steps", Limits{MaxSteps: u64Ptr(0)}, "max_steps"},
	}
	for _, tc := range cases {
		err := tc.limits.Validate()
		if err == nil || !strings.Contains(err.Error(), tc.wantSub) {
			t.Fatalf("%s: Validate() = %v, want error containing %q", tc.name, err, tc.wantSub)
		}
	}
}

func TestDiagnosticKindAndDiagnostic(t *testing.T) {
	// Every built-in kind round-trips through Name and NamedDiagnosticKind.
	builtins := []struct {
		kind DiagnosticKind
		name string
	}{
		{DiagnosticParseError, "ParseError"},
		{DiagnosticUnsupportedSyntax, "UnsupportedSyntax"},
		{DiagnosticInvalidDataValue, "InvalidDataValue"},
		{DiagnosticTimeoutExceeded, "TimeoutExceeded"},
		{DiagnosticSliceExceeded, "SliceExceeded"},
		{DiagnosticMemoryLimitExceeded, "MemoryLimitExceeded"},
		{DiagnosticStepExceeded, "StepExceeded"},
		{DiagnosticExecutionFailure, "ExecutionFailure"},
		{DiagnosticTruncated, "Truncated"},
	}
	for _, b := range builtins {
		if b.kind.Name() != b.name || b.kind.String() != b.name {
			t.Fatalf("kind.Name() = %q, want %q", b.kind.Name(), b.name)
		}
		if b.kind.IsHost() {
			t.Fatalf("built-in kind %q reported IsHost() = true", b.name)
		}
		if NamedDiagnosticKind(b.name) != b.kind {
			t.Fatalf("NamedDiagnosticKind(%q) != %v", b.name, b.kind)
		}
	}

	// Unknown names resolve to host diagnostic kinds.
	host := NamedDiagnosticKind("CustomHostError")
	if !host.IsHost() || host.Name() != "CustomHostError" || host != HostDiagnosticKind("CustomHostError") {
		t.Fatalf("host kind mismatch: %+v", host)
	}

	// Diagnostic preserves unpaired surrogates and decodes them lossily on request.
	diag := Diagnostic{
		Kind:     DiagnosticExecutionFailure,
		Message:  HostStringFromUTF16([]uint16{'e', 'r', 'r', 0xd800}),
		Location: &Location{Line: 3, Column: 7},
		Suggestions: []HostString{
			NewHostString("try again"),
			HostStringFromUTF16([]uint16{0xdc00, '!'}),
		},
	}
	if got := diag.MessageLossy(); got != "err\ufffd" {
		t.Fatalf("MessageLossy() = %q, want %q", got, "err\ufffd")
	}
	sugg := diag.SuggestionsLossy()
	if len(sugg) != 2 || sugg[0] != "try again" || sugg[1] != "\ufffd!" {
		t.Fatalf("SuggestionsLossy() = %q", sugg)
	}

	// Interrupted implements error with the expected message.
	var err error = Interrupted{}
	if err.Error() != "The run was interrupted." {
		t.Fatalf("Interrupted.Error() = %q", err.Error())
	}
}
