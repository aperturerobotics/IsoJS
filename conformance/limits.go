package conformance

import (
	"strconv"
	"strings"

	"github.com/aperturerobotics/isojs/vm"
)

// applyFixtureLimits sets the run limits a case asks for on one of its
// leading comment lines, `// limits: steps=<n> slice=<ms> heap=<bytes>
// timeout=<ms> objects=<n> strings=<n> array=<n>`.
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
		var steps, slice, heap, timeout, objects, strs, array *uint64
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
			case "objects":
				objects = &n
			case "strings":
				strs = &n
			case "array":
				array = &n
			default:
				return
			}
		}
		l.MaxSteps, l.SliceMS, l.MaxHeapBytes = steps, slice, heap
		l.MaxObjects, l.MaxStrings, l.MaxArrayLength = objects, strs, array
		if timeout != nil {
			l.TimeoutMS = timeout
		}
		return
	}
}
