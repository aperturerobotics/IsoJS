package conformance

import (
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/engine"
)

// TestHostCallsOnGoroutines runs asynchronous fixture calls on goroutines,
// as a real host does, and checks the program sees what it sees when they
// run at launch.
func TestHostCallsOnGoroutines(t *testing.T) {
	src := `// host: fixture
const a = host.later(1)
const b = host.pending('y')
let failed
try { await host.laterFail('error') } catch (e) { failed = String(e) }
return [await a, await b, failed]
`
	want := runIsoJS(src, engine.LaunchInline)
	if !strings.HasPrefix(want, "=> [[1],") {
		t.Fatalf("inline run gave %q", want)
	}
	for range 20 {
		if got := runIsoJS(src, engine.LaunchGo); got != want {
			t.Fatalf("goroutine run gave %q, want %q", got, want)
		}
	}
}
