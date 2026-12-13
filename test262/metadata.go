package test262

import (
	"slices"
)

// Metadata holds the parsed YAML frontmatter fields of a Test262 test file.
type Metadata struct {
	// Description is the one-line summary of what the test checks.
	Description string
	// Info is the longer explanation of the test.
	Info string
	// Esid is the ECMAScript specification section identifier.
	Esid string
	// Es5id is the ES5 conformance suite identifier.
	Es5id string
	// Es6id is the ES6 conformance suite identifier.
	Es6id string
	// Includes lists the harness files the test needs loaded.
	Includes []string
	// Flags lists test modifiers such as onlyStrict or async.
	Flags []string
	// Features lists the language features the test exercises.
	Features []string
	// Negative describes the error the test is expected to produce, if any.
	Negative *Negative
}

// HasFlag reports whether flag is listed in the test's flags metadata.
func (m Metadata) HasFlag(flag string) bool {
	return slices.Contains(m.Flags, flag)
}

// IsAsync reports whether the test uses the async Test262 flag.
func (m Metadata) IsAsync() bool {
	return m.HasFlag("async")
}

// IsModule reports whether the test must be parsed as an ECMAScript module.
func (m Metadata) IsModule() bool {
	return m.HasFlag("module")
}

// RequiresStrict reports whether the test must run only in strict mode.
func (m Metadata) RequiresStrict() bool {
	return m.HasFlag("onlyStrict")
}
