// Package conformance holds the IsoJS conformance suite: JavaScript cases whose
// output on IsoJS must match the output recorded from psychoscript, the Rust
// reference implementation IsoJS ports.
//
// Each case is a program body in cases/ or bench/ (`<name>.js`) beside its
// recorded reference output (`<name>.out`). The output format is shared with
// the reference runner in psychoscript/: the program's log lines, then
// `=> <json>` when it returns a non-null value, then `!! <kind>` when it fails,
// where kind is the thrown error's name, `value` for a thrown non-error,
// `syntax` for a compile error, `timeout`, or `crash`.
package conformance

import (
	"bufio"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// knownBrokenPrefix starts a header line marking a case IsoJS is known to fail.
const knownBrokenPrefix = "// known-broken:"

// Case is one conformance program and its recorded reference output.
type Case struct {
	// Name is the file name without the .js extension.
	Name string
	// Path is the path of the .js file.
	Path string
	// Expected is the recorded reference output; empty when HasExpected is false.
	Expected string
	// HasExpected reports whether a .out recording exists.
	HasExpected bool
	// KnownBroken is the reason given by a `// known-broken: <reason>` header
	// line, or empty when IsoJS is expected to match the reference.
	KnownBroken string
}

// LoadCases reads every .js case in dir, sorted by name; a .js path loads
// that one case.
func LoadCases(dir string) ([]*Case, error) {
	// Load a single case file directly.
	if strings.HasSuffix(dir, ".js") {
		c, err := loadCase(dir)
		if err != nil {
			return nil, err
		}
		return []*Case{c}, nil
	}

	// List the case files.
	paths, err := filepath.Glob(filepath.Join(dir, "*.js"))
	if err != nil {
		return nil, err
	}
	slices.Sort(paths)

	// Read each case's header directives and recording.
	cases := make([]*Case, 0, len(paths))
	for _, path := range paths {
		c, err := loadCase(path)
		if err != nil {
			return nil, err
		}
		cases = append(cases, c)
	}
	return cases, nil
}

// loadCase reads one case file and its .out recording.
func loadCase(path string) (*Case, error) {
	// Read the leading comment block for directives.
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	c := &Case{Name: strings.TrimSuffix(filepath.Base(path), ".js"), Path: path}

	// A case may be one long line of source, so a line may be as large as
	// the file.
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<26)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "//") {
			break
		}
		if reason, ok := strings.CutPrefix(line, knownBrokenPrefix); ok {
			c.KnownBroken = strings.TrimSpace(reason)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}

	// Read the reference recording when present.
	out, err := os.ReadFile(strings.TrimSuffix(path, ".js") + ".out")
	switch {
	case err == nil:
		c.Expected, c.HasExpected = string(out), true
	case !os.IsNotExist(err):
		return nil, err
	}
	return c, nil
}
