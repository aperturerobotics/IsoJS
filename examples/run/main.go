// Command run executes a IsoJS program file with a tools.echo host global and prints its outcome.
package main

import (
	"fmt"
	"os"

	"github.com/aperturerobotics/isojs/core"
	_ "github.com/aperturerobotics/isojs/engine"
)

const defaultTimeoutMs uint64 = 2000

// Echo is tools.echo: it gives its first argument's id field, or null.
func Echo(args []core.HostValue) core.Returned {
	if len(args) > 0 {
		if id, ok := args[0].Get("id"); ok {
			return core.Now(id, nil)
		}
	}
	return core.Now(core.NullValue(), nil)
}

// Tools is the tools global: an object holding the async echo function.
func Tools() core.HostValue {
	return core.ObjectValue(core.ObjectField{Key: "echo", Value: core.FuncValue(core.NewAsyncHostFunction(Echo))})
}

// BuildRuntime constructs the example runtime exposing the tools global and a
// 2-second execution timeout.
func BuildRuntime() *core.RuntimeBuilder {
	timeout := defaultTimeoutMs
	return core.NewRuntime().
		WithGlobals(func(*core.Run) []core.NamedGlobal {
			return []core.NamedGlobal{{Name: "tools", Value: Tools()}}
		}).
		WithLimits(core.Limits{TimeoutMs: &timeout})
}

// Execute compiles and runs source, giving its value or its diagnostic.
func Execute(rt *core.RuntimeBuilder, source string) (core.HostValue, *core.Diagnostic) {
	compiled, diag := rt.Compile(source)
	if diag != nil {
		return core.Undefined(), diag
	}
	out := rt.Execute(compiled)
	return out.Data.Value, out.Diagnostic
}

func main() {
	// Require the program path as the first CLI argument.
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: run <program.js>")
		os.Exit(1)
	}
	raw, err := os.ReadFile(os.Args[1])
	if err != nil {
		fmt.Fprintf(os.Stderr, "readable program: %v\n", err)
		os.Exit(1)
	}

	// Execute the program and print its ok or error outcome.
	v, diag := Execute(BuildRuntime(), string(raw))
	if diag != nil {
		fmt.Printf("error: %s\n", diag.Message)
		return
	}
	fmt.Printf("ok: %s\n", core.Data{Value: v}.ToJSONString())
}
