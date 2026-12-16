package conformance

import (
	"encoding/json"
	"strings"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// fixtureGlobal is a host global a case asks for.
type fixtureGlobal struct {
	name  string
	value any
}

// parseFixtureGlobals reads the case's leading `// global <name> = <json>`
// lines: host globals holding plain data, such as an fs object for the
// fs/promises alias. Object keys must be sorted, as the IsoJS side defines
// them in sorted order. The reference runner reads the same lines
// (psychoscript/src/main.rs). A malformed line is skipped.
func parseFixtureGlobals(source string) []fixtureGlobal {
	var out []fixtureGlobal
	for line := range strings.Lines(source) {
		if !strings.HasPrefix(line, "//") {
			break
		}
		rest, ok := strings.CutPrefix(line, "// global ")
		if !ok {
			continue
		}
		name, text, ok := strings.Cut(rest, " = ")
		var value any
		if !ok || json.Unmarshal([]byte(text), &value) != nil {
			continue
		}
		out = append(out, fixtureGlobal{strings.TrimSpace(name), value})
	}
	return out
}

// installFixtureGlobals defines the case's host globals on v.
func installFixtureGlobals(v *vm.Vm, globals []fixtureGlobal) {
	for _, g := range globals {
		v.Global(g.name, engine.GoToVM(v, g.value))
	}
}
