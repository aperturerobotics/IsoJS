// Command isojs provides a JavaScript runner and interactive REPL backed by the IsoJS engine.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// run executes the command with args (without the program name) and returns
// its exit status.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	// Define the command line flags.
	fs := flag.NewFlagSet("isojs", flag.ContinueOnError)
	fs.SetOutput(stderr)
	evalExpr := fs.String("e", "", "evaluate a JavaScript expression and exit")
	defaults := vm.DefaultLimits()
	timeoutMS := fs.Uint64("timeout-ms", *defaults.TimeoutMS, "execution timeout per run in milliseconds (0 for none)")
	maxHeapMiB := fs.Uint64("max-heap", *defaults.MaxHeapBytes>>20, "heap limit in MiB (0 for none)")
	maxSteps := fs.Uint64("max-steps", 0, "step limit per run (0 for none)")
	collect := fs.Bool("collect", false, "reclaim unreachable objects and strings during each run")

	// Read the flags into the session limits.
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	limits := limitsFromFlags(*timeoutMS, *maxHeapMiB, *maxSteps)
	limits.Collect = *collect

	// Create the session that evaluates every input.
	newSession := func() *engine.Session {
		return engine.NewSessionWithConfig(engine.SessionConfig{Stdout: stdout, Stderr: stderr, Limits: limits})
	}
	sess := newSession()

	// One-shot -e evaluation.
	if *evalExpr != "" {
		val, err := sess.Eval(*evalExpr)
		if err != nil {
			fmt.Fprintf(stderr, "Error: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, sess.Format(val))
		return 0
	}

	// File execution if positional file arguments are passed. Files are
	// standard programs, not REPL lines, and share the one session's globals.
	if fs.NArg() > 0 {
		for _, path := range fs.Args() {
			raw, err := os.ReadFile(path)
			if err != nil {
				fmt.Fprintf(stderr, "Error reading %s: %v\n", path, err)
				return 1
			}
			val, err := sess.EvalProgram(string(raw))
			if err != nil {
				fmt.Fprintf(stderr, "Error in %s: %v\n", path, err)
				return 1
			}
			if formatted := sess.Format(val); formatted != "undefined" {
				fmt.Fprintln(stdout, formatted)
			}
		}
		return 0
	}

	// Interactive REPL loop.
	fmt.Fprintln(stdout, "IsoJS REPL: type JavaScript expressions, :help for commands, Ctrl+D to exit.")
	reader := bufio.NewReader(stdin)
	var buf strings.Builder
	for {
		if buf.Len() == 0 {
			fmt.Fprint(stdout, "isojs> ")
		} else {
			fmt.Fprint(stdout, "  ...> ")
		}
		line, err := reader.ReadString('\n')
		if err != nil && err != io.EOF {
			fmt.Fprintf(stderr, "read error: %v\n", err)
			return 1
		}
		trimmed := strings.TrimSpace(line)
		if err == io.EOF && trimmed == "" && buf.Len() == 0 {
			fmt.Fprintln(stdout)
			return 0
		}

		// Handle REPL meta-commands when starting a fresh input.
		if buf.Len() == 0 && strings.HasPrefix(trimmed, ":") {
			switch trimmed {
			case ":exit", ":quit", ":q":
				return 0
			case ":help", ":h":
				fmt.Fprintln(stdout, "Commands:")
				fmt.Fprintln(stdout, "  :help   Show this help")
				fmt.Fprintln(stdout, "  :vars   List persisted top-level bindings")
				fmt.Fprintln(stdout, "  :reset  Reset the session VM")
				fmt.Fprintln(stdout, "  :exit   Quit the REPL")
			case ":vars":
				names := sess.VarNames()
				sort.Strings(names)
				if len(names) == 0 {
					fmt.Fprintln(stdout, "(no user bindings)")
				} else {
					fmt.Fprintln(stdout, strings.Join(names, ", "))
				}
			case ":reset":
				sess = newSession()
				fmt.Fprintln(stdout, "Session reset.")
			default:
				fmt.Fprintf(stdout, "Unknown command %q (try :help)\n", trimmed)
			}
			if err == io.EOF {
				return 0
			}
			continue
		}

		buf.WriteString(line)
		code := buf.String()
		if !isBalanced(code) && err != io.EOF {
			continue
		}
		buf.Reset()

		val, evalErr := sess.Eval(code)
		if evalErr != nil {
			fmt.Fprintf(stderr, "Error: %v\n", evalErr)
			// A limit stop leaves the VM failed for good, so start a fresh session.
			if sess.VM().Fatal != nil {
				sess = newSession()
				fmt.Fprintln(stderr, "Session reset after a limit was exceeded.")
			}
		} else {
			fmt.Fprintln(stdout, sess.Format(val))
		}
		if err == io.EOF {
			return 0
		}
	}
}

// limitsFromFlags builds the session limits from the flag values: the timeout
// in milliseconds, the heap cap in MiB and the step cap, where zero means none.
func limitsFromFlags(timeoutMS, maxHeapMiB, maxSteps uint64) vm.Limits {
	// Set each limit whose flag is nonzero.
	var limits vm.Limits
	if timeoutMS > 0 {
		limits.TimeoutMS = &timeoutMS
	}
	if maxHeapMiB > 0 {
		heap := maxHeapMiB << 20
		limits.MaxHeapBytes = &heap
	}
	if maxSteps > 0 {
		limits.MaxSteps = &maxSteps
	}
	return limits
}

// isBalanced reports whether braces, parens, and brackets outside strings are closed.
func isBalanced(s string) bool {
	// Scan the source, tracking string quote state and bracket depth outside strings.
	depth := 0
	var quote byte
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"', '`':
			quote = c
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		}
	}
	return depth <= 0 && quote == 0
}
