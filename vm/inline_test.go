package vm

import (
	osexec "os/exec"
	"path/filepath"
	"regexp"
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

// factoryLine matches the inliner's report of a function in builtins that
// it may inline and whose body builds a closure.
var factoryLine = regexp.MustCompile(`(builtins/\S+): can inline (\w+) with cost \d+ as: func\(.*func literal`)

// TestNativeFactoriesStayOutOfLine checks that every builtins function that
// returns a closure, such as lunaryFast building each Math method, is marked
// go:noinline. Where the compiler inlines such a factory, as into a table of
// natives, it compiles the closure from a copy whose calls it never inlines,
// so each native call paid real calls to Arg, NumValue or BoolValue; marking
// the factories cut a loop of Math, Map.has, string and typed array calls by
// 2 percent of its instructions.
func TestNativeFactoriesStayOutOfLine(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles the builtins")
	}

	// Find the go tool as TestDispatchLoopsStaySmall does.
	gobin := "go"
	if root := runtime.GOROOT(); root != "" {
		gobin = filepath.Join(root, "bin", "go")
	}
	if _, err := osexec.LookPath(gobin); err != nil {
		t.Skipf("no go tool: %v", err)
	}

	// Compile the builtins with the inliner's decisions printed.
	out, err := osexec.Command(gobin, "build", "-gcflags=-m=2", "-o", "/dev/null", "../builtins/...").CombinedOutput()
	if err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}

	// A marked factory reports that it cannot inline, so any match is one
	// that lacks the mark.
	for _, m := range factoryLine.FindAllStringSubmatch(string(out), -1) {
		t.Errorf("%s: %s returns a closure; mark it //go:noinline", m[1], m[2])
	}
}
