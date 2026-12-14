// Command goja-conformance runs IsoJS conformance cases on goja, a pure Go
// ECMAScript engine, as a second timing reference beside psychoscript.
//
// Usage: goja-conformance [-repeat N] <case.js>...
//
// For each case it prints one JSON line {"name", "output", "ms"} in the format
// of the psychoscript reference runner (see conformance/README.md). A case is a
// program body that may await and return at top level, so the runner wraps it
// in an async function and drains goja's job queue. ms holds N timings of
// compiling and running the case on a fresh goja runtime. goja is not the
// conformance oracle: its output is reported so a reader can see whether it
// computed the recorded result, but it never fails the suite.
//
// It is its own module so IsoJS never depends on goja.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dop251/goja"
)

// result is one case's output and timings, matching conformance.Result.
type result struct {
	// Name is the case name.
	Name string `json:"name"`
	// Output is the run's output in the conformance format.
	Output string `json:"output"`
	// MS holds the wall time in milliseconds of each timed run.
	MS []float64 `json:"ms"`
}

// main runs each case once for its output and then times it.
func main() {
	// Parse the flags and case paths.
	repeat := flag.Int("repeat", 1, "timed runs per case after the output run")
	flag.Parse()
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: goja-conformance [-repeat N] <case.js>...")
		os.Exit(2)
	}

	// Run and time each case on fresh runtimes.
	enc := json.NewEncoder(os.Stdout)
	for _, path := range flag.Args() {
		src, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		res := result{
			Name:   strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)),
			Output: run(string(src)),
		}
		for range *repeat {
			start := time.Now()
			run(string(src))
			res.MS = append(res.MS, float64(time.Since(start).Microseconds())/1000)
		}
		if err := enc.Encode(res); err != nil {
			os.Exit(2)
		}
	}
}

// run compiles and runs source as an async program body on a fresh runtime
// and gives its output in the conformance format.
func run(source string) string {
	// Build a runtime whose console.log writes to the capture buffer.
	var logs strings.Builder
	rt := goja.New()
	console := rt.NewObject()
	_ = console.Set("log", func(call goja.FunctionCall) goja.Value {
		parts := make([]string, len(call.Arguments))
		for i, a := range call.Arguments {
			parts[i] = a.String()
		}
		logs.WriteString(strings.Join(parts, " ") + "\n")
		return goja.Undefined()
	})
	_ = rt.Set("console", console)

	// Run the body as an async function; goja drains its jobs on return.
	v, err := rt.RunString("(async () => {\n" + source + "\n})()")
	if err != nil {
		return logs.String() + "!! " + errorName(err) + "\n"
	}
	p, ok := v.Export().(*goja.Promise)
	if !ok {
		return logs.String() + "!! value\n"
	}
	switch p.State() {
	case goja.PromiseStateRejected:
		return logs.String() + "!! " + thrownName(p.Result()) + "\n"
	case goja.PromiseStatePending:
		return logs.String() + "!! Error\n"
	}

	// Cross the result as JSON, printing nothing for a null result.
	stringify, _ := goja.AssertFunction(rt.Get("JSON").ToObject(rt).Get("stringify"))
	text, err := stringify(goja.Undefined(), p.Result())
	if err != nil || goja.IsUndefined(text) || text.String() == "null" {
		return output(logs.String())
	}
	return logs.String() + "=> " + text.String() + "\n"
}

// errorName names a run error: a thrown exception's error name, or syntax.
func errorName(err error) string {
	if ex, ok := err.(*goja.Exception); ok {
		return thrownName(ex.Value())
	}
	return "syntax"
}

// thrownName names a thrown value by its name property, or value.
func thrownName(v goja.Value) string {
	obj, ok := v.(*goja.Object)
	if !ok {
		return "value"
	}
	name := obj.Get("name")
	if name == nil || !strings.HasSuffix(name.String(), "Error") {
		return "value"
	}
	return name.String()
}

// output gives an empty output one blank line, as the reference runner does.
func output(s string) string {
	if s == "" {
		return "\n"
	}
	return s
}
