package engine_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/engine"
)

// TestConsoleTimeLogGetterPreservesTrailingArgs verifies that a JS getter
// triggered while converting console.timeLog's label argument does not corrupt
// trailing arguments on the VM operand stack.
func TestConsoleTimeLogGetterPreservesTrailingArgs(t *testing.T) {
	// Run the sparse-array getter reproducer and capture console output.
	var out bytes.Buffer
	sess := engine.NewSession(&out)
	code := `
Object.defineProperty(Object.prototype, "0", {
	get() { let a = 111, b = 222, c = 333, d = 444; return "t"; },
	configurable: true
});
console.time("t");
console.timeLog(new Array(1), "EXPECTED_ARG_1");
console.log(new Array(1), "EXPECTED_LOG_ARG");
`
	if _, err := sess.Eval(code); err != nil {
		t.Fatalf("eval failed: %v", err)
	}

	// Verify both timeLog and log preserved their trailing string arguments.
	got := out.String()
	if !strings.Contains(got, "EXPECTED_ARG_1") {
		t.Fatalf("console.timeLog corrupted trailing argument; output=%q", got)
	}
	if !strings.Contains(got, "EXPECTED_LOG_ARG") {
		t.Fatalf("console.log corrupted trailing argument; output=%q", got)
	}
}
