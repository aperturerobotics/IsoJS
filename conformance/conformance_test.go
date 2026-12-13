package conformance

import (
	"context"
	"os"
	"testing"
)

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
