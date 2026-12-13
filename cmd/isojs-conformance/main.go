// Command isojs-conformance runs the conformance suite against IsoJS, compares
// each case with its psychoscript recording, and reports benchmark timings
// beside the reference runner's timings.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"slices"
	"sync"

	"github.com/aperturerobotics/isojs/conformance"
)

// main parses flags, runs the suite, and exits 1 on any failing verdict.
func main() {
	// Serve a child case run when this process is one.
	conformance.ServeChild()

	// Parse the flags and case directories.
	repeat := flag.Int("repeat", 0, "timed runs per case after the output run")
	reference := flag.String("reference", "", "JSON lines of psychoscript timings from the reference runner")
	summary := flag.String("summary", "", "append a markdown summary to this file (e.g. $GITHUB_STEP_SUMMARY)")
	jobs := flag.Int("j", max(1, runtime.NumCPU()/2), "cases run in parallel; timings use 1")
	verbose := flag.Bool("v", false, "also print the diffs of known-broken cases")
	flag.Parse()

	// Default to the suite's own directories.
	dirs := flag.Args()
	if len(dirs) == 0 {
		dirs = []string{"conformance/cases", "conformance/bench"}
	}
	os.Exit(run(dirs, *repeat, *reference, *summary, *jobs, *verbose))
}

// row is one case's verdict and timings.
type row struct {
	// c is the case.
	c *conformance.Case
	// res is the IsoJS run.
	res conformance.Result
	// verdict classifies res against the recording.
	verdict conformance.Verdict
}

// run executes the suite and writes the reports, giving the exit code.
func run(dirs []string, repeat int, reference, summary string, jobs int, verbose bool) int {
	// Load the cases and the reference timings.
	var cases []*conformance.Case
	for _, dir := range dirs {
		cs, err := conformance.LoadCases(dir)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		cases = append(cases, cs...)
	}
	ref, err := loadReference(reference)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}

	// Run the cases; timed runs go one at a time so they do not contend.
	if repeat > 0 {
		jobs = 1
	}
	rows := make([]row, len(cases))
	var wg sync.WaitGroup
	sem := make(chan struct{}, jobs)
	for i, c := range cases {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			res := conformance.RunCase(context.Background(), c, repeat)
			rows[i] = row{c: c, res: res, verdict: conformance.Judge(c, res.Output)}
		}()
	}
	wg.Wait()

	// Print each failure, then the summary.
	failed := 0
	counts := map[conformance.Verdict]int{}
	for _, r := range rows {
		counts[r.verdict]++
		if r.verdict.Failed() {
			failed++
		}
		if r.verdict.Failed() || (verbose && r.verdict == conformance.KnownBroken) {
			fmt.Printf("%s %s\n--- psychoscript\n%s--- isojs\n%s\n", r.verdict, r.c.Path, r.c.Expected, r.res.Output)
		}
	}
	fmt.Printf("%d cases: %d pass, %d known-broken, %d failing\n",
		len(rows), counts[conformance.Pass], counts[conformance.KnownBroken], failed)
	if repeat > 0 {
		writeTable(os.Stdout, rows, ref)
	}
	if summary != "" {
		if err := writeSummary(summary, rows, ref, counts, failed); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
	}
	if failed > 0 {
		return 1
	}
	return 0
}

// loadReference reads the reference runner's JSON lines into timings by name.
func loadReference(path string) (map[string][]float64, error) {
	// Give no timings without a reference file.
	ref := map[string][]float64{}
	if path == "" {
		return ref, nil
	}

	// Decode one result per line.
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<24)
	for sc.Scan() {
		var r conformance.Result
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		ref[r.Name] = r.MS
	}
	return ref, sc.Err()
}

// median gives the median of ms, or 0 when empty.
func median(ms []float64) float64 {
	if len(ms) == 0 {
		return 0
	}
	s := slices.Clone(ms)
	slices.Sort(s)
	return s[len(s)/2]
}

// writeTable writes a markdown table of median timings for timed cases.
func writeTable(w io.Writer, rows []row, ref map[string][]float64) {
	fmt.Fprintln(w, "\n| case | verdict | isojs ms | psychoscript ms | ratio |")
	fmt.Fprintln(w, "|---|---|---:|---:|---:|")
	for _, r := range rows {
		if len(r.res.MS) == 0 {
			continue
		}
		iso, psy := median(r.res.MS), median(ref[r.c.Name])
		ratio := "-"
		if psy > 0 {
			ratio = fmt.Sprintf("%.1fx", iso/psy)
		}
		fmt.Fprintf(w, "| %s | %s | %.2f | %.2f | %s |\n", r.c.Name, r.verdict, iso, psy, ratio)
	}
}

// writeSummary appends the verdict counts, failures, and timing table to path.
func writeSummary(path string, rows []row, ref map[string][]float64, counts map[conformance.Verdict]int, failed int) error {
	// Open the summary for appending.
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	// Write the counts, the failing cases, and the timings.
	fmt.Fprintf(f, "## IsoJS conformance\n\n%d cases: %d pass, %d known-broken, %d failing\n\n",
		len(rows), counts[conformance.Pass], counts[conformance.KnownBroken], failed)
	for _, r := range rows {
		if r.verdict.Failed() {
			fmt.Fprintf(f, "- **%s** `%s`\n", r.verdict, r.c.Path)
		}
	}
	writeTable(f, rows, ref)
	return nil
}
