// Command live runs the wake-to-post, 60 fps frame loop, and idle memory benchmarks.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/aperturerobotics/isojs/live"
)

func run(cfg live.Config, compile live.ProgramCompiler, errOut io.Writer) int {
	if _, err := live.RunAll(cfg, compile); err != nil {
		fmt.Fprintf(errOut, "live benchmark failed: %v\n", err)
		return 1
	}
	return 0
}

func main() {
	os.Exit(run(live.DefaultConfig(), live.LocalCompiler, os.Stderr))
}
