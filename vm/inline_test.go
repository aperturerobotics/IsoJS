package vm

import (
	osexec "os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestDispatchLoopsStaySmall checks that the compiler does not consider
// runFrames or runHot big. Past 5000 nodes it cuts the inlining budget of
// every call inside the function to 20, so the frame helpers each call
// runs (reserve, pushFrameSlot, takeFrame) become real calls: one more
// branch in runFrames once cost a recursive call benchmark 26% more
// instructions. A change that crosses the line must shrink the loop, for
// example by moving a slow case into execOp, before it lands.
func TestDispatchLoopsStaySmall(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles the package")
	}

	// Find the go tool: GOROOT's own when the test binary knows it, which
	// -trimpath hides, and otherwise the one on PATH.
	gobin := "go"
	if root := runtime.GOROOT(); root != "" {
		gobin = filepath.Join(root, "bin", "go")
	}
	if _, err := osexec.LookPath(gobin); err != nil {
		t.Skipf("no go tool: %v", err)
	}

	// Compile this package with the inliner's decisions printed.
	out, err := osexec.Command(gobin, "build", "-gcflags=-m=2", "-o", "/dev/null", ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}

	// Each loop must appear among the decisions, and neither as big.
	text := string(out)
	for _, fn := range []string{"(*Vm).runFrames", "(*Vm).runHot"} {
		if !strings.Contains(text, "cannot inline "+fn+":") {
			t.Fatalf("no inlining decision for %s", fn)
		}
		if strings.Contains(text, "function "+fn+" considered 'big'") {
			t.Errorf("%s is big: the compiler stops inlining its helpers", fn)
		}
	}
}
