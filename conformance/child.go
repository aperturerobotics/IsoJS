package conformance

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Child process environment. A parent re-executes its own binary with
// envCase set; the child runs that one case and exits, so a Go stack overflow
// or a hang in IsoJS fails one case instead of the whole suite.
const (
	// envCase names the case file the child runs.
	envCase = "ISOJS_CONFORMANCE_CASE"
	// envRepeat is the number of timed runs after the output run.
	envRepeat = "ISOJS_CONFORMANCE_REPEAT"
)

// childTimeout bounds one child process. It sits above runTimeoutMS so the VM
// limit fires first; the process limit catches loops that ignore it.
const childTimeout = 20 * time.Second * slowdown

// Result is one case run's output and timings.
type Result struct {
	// Name is the case name.
	Name string `json:"name"`
	// Output is the run's output in the conformance format.
	Output string `json:"output"`
	// MS holds the wall time in milliseconds of each timed run.
	MS []float64 `json:"ms"`
}

// ServeChild runs the case named by the environment and exits when this
// process is a conformance child. Call it first in main and TestMain.
func ServeChild() {
	// Return to the caller unless this process is a child.
	path := os.Getenv(envCase)
	if path == "" {
		return
	}
	repeat, _ := strconv.Atoi(os.Getenv(envRepeat))

	// Run once for the output, then the timed runs.
	src, err := os.ReadFile(path)
	if err != nil {
		os.Stderr.WriteString(err.Error() + "\n")
		os.Exit(2)
	}
	res := Result{Output: RunIsoJS(string(src))}
	for _, d := range TimeIsoJS(string(src), repeat) {
		res.MS = append(res.MS, float64(d.Microseconds())/1000)
	}

	// Report on stdout and exit.
	if err := json.NewEncoder(os.Stdout).Encode(res); err != nil {
		os.Exit(2)
	}
	os.Exit(0)
}

// RunCase runs c in a child process with repeat timed runs. A child that
// overruns childTimeout gives `!! timeout`; one that dies without a report
// gives `!! crash`.
func RunCase(ctx context.Context, c *Case, repeat int) Result {
	// Locate this binary to re-execute as the child.
	self, err := os.Executable()
	if err != nil {
		return Result{Name: c.Name, Output: "!! crash\n"}
	}

	// Run the child for the case under the process limit.
	ctx, cancel := context.WithTimeout(ctx, childTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, self)
	cmd.Env = append(os.Environ(), envCase+"="+c.Path, envRepeat+"="+strconv.Itoa(repeat))
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	runErr := cmd.Run()

	// Map a timeout or a missing report to its kind.
	if ctx.Err() != nil {
		return Result{Name: c.Name, Output: "!! timeout\n"}
	}
	var res Result
	if err := json.Unmarshal(stdout.Bytes(), &res); err != nil || runErr != nil {
		return Result{Name: c.Name, Output: "!! crash\n"}
	}
	res.Name = c.Name
	return res
}

// Verdict classifies a case run against its recording.
type Verdict int

const (
	// Pass means IsoJS matched the reference.
	Pass Verdict = iota
	// Fail means IsoJS differed from the reference on a case not marked broken.
	Fail
	// KnownBroken means IsoJS differed on a case marked known-broken.
	KnownBroken
	// Fixed means IsoJS matched on a case still marked known-broken; the
	// marker must be removed, so it counts as a failure.
	Fixed
	// Unrecorded means the case has no .out recording.
	Unrecorded
)

// String names the verdict for reports.
func (v Verdict) String() string {
	return [...]string{"pass", "FAIL", "known-broken", "FIXED (remove known-broken)", "UNRECORDED"}[v]
}

// Failed reports whether the verdict fails the suite.
func (v Verdict) Failed() bool { return v == Fail || v == Fixed || v == Unrecorded }

// Judge compares a run's output with the case's recording.
func Judge(c *Case, output string) Verdict {
	switch match := strings.TrimRight(output, "\n") == strings.TrimRight(c.Expected, "\n"); {
	case !c.HasExpected:
		return Unrecorded
	case match && c.KnownBroken != "":
		return Fixed
	case match:
		return Pass
	case c.KnownBroken != "":
		return KnownBroken
	default:
		return Fail
	}
}
