// Package test262 parses Test262 conformance test frontmatter metadata.
package test262

import (
	"errors"
	"strings"
)

// ErrMissingFrontmatter is returned when a Test262 source file does not contain
// a delimited /*--- ... ---*/ metadata block.
var ErrMissingFrontmatter = errors.New("missing test262 frontmatter block")

const (
	frontmatterStart = "/*---"
	frontmatterEnd   = "---*/"
)

// Negative describes an expected error phase and error constructor name for a
// negative Test262 test.
type Negative struct {
	// Phase is the stage at which the error occurs, such as parse or runtime.
	Phase string
	// Type is the name of the expected error constructor.
	Type string
}

// ParseFrontmatter extracts and parses the /*--- ... ---*/ frontmatter block
// from a Test262 source file.
func ParseFrontmatter(source string) (Metadata, error) {
	// Locate the frontmatter delimiters in the source text.
	startIdx := strings.Index(source, frontmatterStart)
	if startIdx < 0 {
		return Metadata{}, ErrMissingFrontmatter
	}
	bodyStart := startIdx + len(frontmatterStart)
	endRel := strings.Index(source[bodyStart:], frontmatterEnd)
	if endRel < 0 {
		return Metadata{}, ErrMissingFrontmatter
	}

	// Parse line-oriented YAML fields inside the frontmatter block.
	lines := strings.Split(source[bodyStart:bodyStart+endRel], "\n")
	var meta Metadata
	var activeList string
	inNegative := false

	// Walk the frontmatter lines, tracking nested negative and list sections.
	for _, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		// Handle indented entries under negative or multi-line list keys.
		if strings.HasPrefix(rawLine, " ") || strings.HasPrefix(rawLine, "\t") {
			if inNegative {
				parseNegativeField(&meta, trimmed)
				continue
			}
			if activeList != "" && strings.HasPrefix(trimmed, "-") {
				item := unquoteYAML(strings.TrimSpace(strings.TrimPrefix(trimmed, "-")))
				appendListField(&meta, activeList, item)
				continue
			}
			continue
		}

		// Reset nested section state when a new top-level key starts.
		activeList = ""
		inNegative = false

		key, val, ok := strings.Cut(trimmed, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)

		switch key {
		case "description":
			meta.Description = unquoteYAML(val)
		case "info":
			meta.Info = unquoteYAML(val)
		case "esid":
			meta.Esid = unquoteYAML(val)
		case "es5id":
			meta.Es5id = unquoteYAML(val)
		case "es6id":
			meta.Es6id = unquoteYAML(val)
		case "includes", "flags", "features":
			if val == "" {
				activeList = key
			} else {
				for _, item := range parseInlineList(val) {
					appendListField(&meta, key, item)
				}
			}
		case "negative":
			inNegative = true
			if meta.Negative == nil {
				meta.Negative = &Negative{}
			}
		}
	}

	return meta, nil
}

func parseNegativeField(meta *Metadata, line string) {
	// Parse phase or type entries inside the negative section.
	if meta.Negative == nil {
		meta.Negative = &Negative{}
	}
	key, val, ok := strings.Cut(line, ":")
	if !ok {
		return
	}
	key = strings.TrimSpace(key)
	val = unquoteYAML(strings.TrimSpace(val))
	switch key {
	case "phase":
		meta.Negative.Phase = val
	case "type":
		meta.Negative.Type = val
	}
}

func appendListField(meta *Metadata, field, item string) {
	// Append non-empty items to the targeted metadata slice.
	if item == "" {
		return
	}
	switch field {
	case "includes":
		meta.Includes = append(meta.Includes, item)
	case "flags":
		meta.Flags = append(meta.Flags, item)
	case "features":
		meta.Features = append(meta.Features, item)
	}
}

func parseInlineList(raw string) []string {
	// Split bracketed YAML inline lists like [a, b, c].
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if item := unquoteYAML(strings.TrimSpace(part)); item != "" {
			out = append(out, item)
		}
	}
	return out
}

func unquoteYAML(s string) string {
	// Strip matching single or double quotes around a scalar value.
	if len(s) >= 2 {
		if (s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'') {
			return s[1 : len(s)-1]
		}
	}
	return s
}
