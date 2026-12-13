package regexp

import (
	"regexp"
	"strings"
)

// RegExpData stores the compiled regular expression and mutable lastIndex state.
type RegExpData struct {
	Source    string
	Flags     string
	Regex     *regexp.Regexp
	LastIndex float64
}

// Has reports whether flag is enabled on r.
func (r *RegExpData) Has(flag byte) bool {
	return strings.IndexByte(r.Flags, flag) >= 0
}

// Global reports whether the 'g' flag is set.
func (r *RegExpData) Global() bool { return r.Has('g') }

// Sticky reports whether the 'y' flag is set.
func (r *RegExpData) Sticky() bool { return r.Has('y') }

// FullUnicode reports whether either 'u' or 'v' is set.
func (r *RegExpData) FullUnicode() bool { return r.Has('u') || r.Has('v') }
