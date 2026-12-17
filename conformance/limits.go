package conformance

import (
	"strconv"
	"strings"

	"github.com/aperturerobotics/isojs/vm"
)

// applyFixtureLimits sets the run limits a case asks for on one of its
// leading comment lines, `// limits: steps=<n> slice=<ms> heap=<bytes>
// timeout=<ms>`.
// Each key is optional; a malformed line sets nothing. The reference runner
// reads the same line (psychoscript/src/main.rs FixtureLimits).
func applyFixtureLimits(source string, l *vm.Limits) {
	for _, line := range strings.Split(source, "\n") {
		if !strings.HasPrefix(line, "//") {
			return
		}
		rest, ok := strings.CutPrefix(line, "// limits:")
		if !ok {
			continue
		}

		// Parse every field before setting any, so a malformed line sets
		// nothing.
		var steps, slice, heap, timeout *uint64
		for _, field := range strings.Fields(rest) {
			key, value, _ := strings.Cut(field, "=")
			n, err := strconv.ParseUint(value, 10, 64)
			if err != nil || n == 0 {
				return
			}
			switch key {
			case "steps":
				steps = &n
			case "slice":
				slice = &n
			case "heap":
				heap = &n
			case "timeout":
				timeout = &n
			default:
				return
			}
		}
		l.MaxSteps, l.SliceMS, l.MaxHeapBytes = steps, slice, heap
		if timeout != nil {
			l.TimeoutMS = timeout
		}
		return
	}
}
