package conformance

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
)

// serial lets one case rerun at a time after timing out under the load of
// the parallel run, so the VM's wall-clock limit, which matches the
// reference runner's, judges the case and not the machine.
var serial sync.Mutex

// TestMain serves child case runs before running the tests.
func TestMain(m *testing.M) {
	ServeChild()
	os.Exit(m.Run())
}

// TestConformance runs every case and bench program and compares its output
// with the psychoscript recording.
func TestConformance(t *testing.T) {
	for _, dir := range []string{"cases", "bench"} {
		cases, err := LoadCases(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cases {
			t.Run(dir+"/"+c.Name, func(t *testing.T) {
				t.Parallel()
				res := RunCase(context.Background(), c, 0)
				if Judge(c, res.Output) != Pass && timedOut(res.Output) {
					serial.Lock()
					res = RunCase(context.Background(), c, 0)
					serial.Unlock()
				}
				switch v := Judge(c, res.Output); v {
				case KnownBroken:
					t.Skipf("known-broken: %s", c.KnownBroken)
				case Fixed:
					t.Errorf("passes but is marked known-broken (%s); remove the marker", c.KnownBroken)
				case Unrecorded:
					t.Errorf("no .out recording; run the psychoscript runner with --record")
				case Fail:
					t.Errorf("output differs\n--- psychoscript\n%s--- isojs\n%s", c.Expected, res.Output)
				}
			})
		}
	}
}

// timedOut reports whether a case's output ends in a timeout, from the VM's
// limit or the child process limit.
func timedOut(output string) bool {
	return strings.HasSuffix(output, "!! timeout\n")
}
