// Command isojs-repl provides an interactive JavaScript REPL backed by the IsoJS engine.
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
)

func main() {
	// Parse the command line flags.
	evalExpr := flag.String("e", "", "evaluate a JavaScript expression and exit")
	flag.Parse()

	// Create the session that evaluates every input.
	sess := engine.NewSession(os.Stdout)

	// One-shot -e evaluation.
	if *evalExpr != "" {
		val, err := sess.Eval(*evalExpr)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(sess.Format(val))
		return
	}

	// File execution if positional file arguments are passed.
	if flag.NArg() > 0 {
		for _, path := range flag.Args() {
			raw, err := os.ReadFile(path)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error reading %s: %v\n", path, err)
				os.Exit(1)
			}
			val, err := sess.Eval(string(raw))
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error in %s: %v\n", path, err)
				os.Exit(1)
			}
			if formatted := sess.Format(val); formatted != "undefined" {
				fmt.Println(formatted)
			}
		}
		return
	}

	// Interactive REPL loop.
	fmt.Println("IsoJS REPL: type JavaScript expressions, :help for commands, Ctrl+D to exit.")
	reader := bufio.NewReader(os.Stdin)
	var buf strings.Builder
	for {
		if buf.Len() == 0 {
			fmt.Print("isojs> ")
		} else {
			fmt.Print("  ...> ")
		}
		line, err := reader.ReadString('\n')
		if err != nil && err != io.EOF {
			fmt.Fprintf(os.Stderr, "read error: %v\n", err)
			os.Exit(1)
		}
		trimmed := strings.TrimSpace(line)
		if err == io.EOF && trimmed == "" && buf.Len() == 0 {
			fmt.Println()
			return
		}

		// Handle REPL meta-commands when starting a fresh input.
		if buf.Len() == 0 && strings.HasPrefix(trimmed, ":") {
			switch trimmed {
			case ":exit", ":quit", ":q":
				return
			case ":help", ":h":
				fmt.Println("Commands:")
				fmt.Println("  :help   Show this help")
				fmt.Println("  :vars   List persisted top-level bindings")
				fmt.Println("  :reset  Reset the session VM")
				fmt.Println("  :exit   Quit the REPL")
			case ":vars":
				names := sess.VarNames()
				sort.Strings(names)
				if len(names) == 0 {
					fmt.Println("(no user bindings)")
				} else {
					fmt.Println(strings.Join(names, ", "))
				}
			case ":reset":
				sess = engine.NewSession(os.Stdout)
				fmt.Println("Session reset.")
			default:
				fmt.Printf("Unknown command %q (try :help)\n", trimmed)
			}
			if err == io.EOF {
				return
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
			fmt.Fprintf(os.Stderr, "Error: %v\n", evalErr)
		} else {
			fmt.Println(sess.Format(val))
		}
		if err == io.EOF {
			return
		}
	}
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
