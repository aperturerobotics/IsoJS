// Package regex is the ECMAScript regular expression engine. The compiler
// uses it to reject an invalid literal while parsing, and the RegExp
// built-ins to match.
package regex

import (
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"
)

// flagOrder lists the RegExp flags in their canonical order.
const flagOrder = "dgimsuvy"

// Indices of flags in flagOrder.
const (
	flagIndexIgnoreCase = 2
	flagIndexMultiline  = 3
	flagIndexDotAll     = 4
	flagIndexUnicode    = 5
	flagIndexSets       = 6
	flagIndexSticky     = 7
)

// ErrInvalidFlags reports flags that are unknown, repeated, or combine u
// with v.
var ErrInvalidFlags = errors.New("Invalid flags supplied to RegExp constructor.")

// Compile validates flags, returning them in canonical order, and compiles
// pattern, a WTF-8 string. It fails with ErrInvalidFlags or the pattern's
// syntax error. A Regex is immutable, so Compile returns the same Regex for a
// pattern and flags it compiled recently; see compileCache.
func Compile(pattern, flags string) (*Regex, string, error) {
	// Serve a recent compile from the cache, else compile and remember it.
	if re, canonical, ok := compiled.get(pattern, flags); ok {
		return re, canonical, nil
	}
	re, canonical, err := compileUncached(pattern, flags)
	if err == nil {
		compiled.put(pattern, flags, re, canonical)
	}
	return re, canonical, err
}

// compileUncached is Compile without the cache.
func compileUncached(pattern, flags string) (*Regex, string, error) {
	// Reject unknown and repeated flags, and the combination of u with v.
	var seen [len(flagOrder)]bool
	for i := 0; i < len(flags); i++ {
		idx := strings.IndexByte(flagOrder, flags[i])
		if idx < 0 || seen[idx] {
			return nil, "", ErrInvalidFlags
		}
		seen[idx] = true
	}
	if seen[flagIndexUnicode] && seen[flagIndexSets] {
		return nil, "", ErrInvalidFlags
	}

	// Spell the accepted flags in canonical order.
	var canonical strings.Builder
	for i := range seen {
		if seen[i] {
			canonical.WriteByte(flagOrder[i])
		}
	}

	// Compile the pattern with the parsed flags.
	pf := parseFlags{
		icase:       seen[flagIndexIgnoreCase],
		multiline:   seen[flagIndexMultiline],
		dotAll:      seen[flagIndexDotAll],
		unicode:     seen[flagIndexUnicode],
		unicodeSets: seen[flagIndexSets],
	}
	cps := patternCodePoints(pattern)
	if msg := checkSyntax(codeUnitsOf(cps), pf.mode()); msg != "" {
		return nil, "", errors.New(msg)
	}
	prog, err := compileProgram(cps, pf)
	if err != nil {
		return nil, "", err
	}
	return newRegex(prog, pf.unicode, pf.unicode || pf.unicodeSets, seen[flagIndexSticky]), canonical.String(), nil
}

// CheckLiteral reports the first early error of a regular expression
// literal: ErrInvalidFlags for bad flags, else the syntax check's message.
// As in psychoscript it does not compile the pattern, whose cost depends on
// what the pattern holds; the program compiles it where it evaluates it.
func CheckLiteral(pattern, flags string) error {
	// Check the flags by compiling the empty pattern, then the syntax in the flags' grammar.
	if _, _, err := Compile("", flags); err != nil {
		return err
	}
	mode := modeLegacy
	switch {
	case strings.IndexByte(flags, 'v') >= 0:
		mode = modeUnicodeSets
	case strings.IndexByte(flags, 'u') >= 0:
		mode = modeUnicode
	}
	if msg := checkSyntax(codeUnitsOf(patternCodePoints(pattern)), mode); msg != "" {
		return errors.New(msg)
	}
	return nil
}

// mode is the syntax check's grammar for the flags.
func (f parseFlags) mode() syntaxMode {
	switch {
	case f.unicodeSets:
		return modeUnicodeSets
	case f.unicode:
		return modeUnicode
	}
	return modeLegacy
}

// compileProgram parses and emits a pattern as psychoscript does: duplicate
// named references expand first; under u or v the pattern parses as code
// points; otherwise as UTF-16 code units, falling back to code points when
// that fails.
func compileProgram(cps []uint32, pf parseFlags) (*program, error) {
	// Expand references to repeated names, then parse in the flags' grammar and emit.
	if expanded, ok := rewriteNamedRefs(cps, pf.unicodeSets); ok {
		cps = expanded
	}
	var root *node
	var err error
	if pf.unicode || pf.unicodeSets {
		root, err = parsePattern(cps, pf)
	} else if root, err = parsePattern(codeUnitsOf(cps), pf); err != nil {
		root, err = parsePattern(cps, pf)
	}
	if err != nil {
		return nil, err
	}
	return emitProgram(root, pf), nil
}

// patternCodePoints decodes a WTF-8 pattern into code points, keeping a
// lone surrogate as its own value.
func patternCodePoints(pattern string) []uint32 {
	out := make([]uint32, 0, len(pattern))
	for i := 0; i < len(pattern); {
		cp, size := decodeWTF8(pattern[i:])
		i += size
		out = append(out, uint32(cp))
	}
	return out
}

// codeUnitsOf splits supplementary code points into surrogate pairs.
func codeUnitsOf(cps []uint32) []uint32 {
	out := make([]uint32, 0, len(cps))
	for _, c := range cps {
		if c > 0xFFFF {
			c -= 0x10000
			out = append(out, 0xD800+c>>10, 0xDC00+c&0x3FF)
			continue
		}
		out = append(out, c)
	}
	return out
}

// rewriteNamedRefs turns each \k<name> outside a class whose name two or
// more groups carry into (?:\i\j...), a backreference to every such group,
// since at most one of them participates. regress binds a name to its first
// group only. The scan follows psychoscript's scan_named_refs.
func rewriteNamedRefs(cps []uint32, nestedClasses bool) ([]uint32, bool) {
	// Define the scan's record and readers.
	type ref struct {
		start, end int
		name       string
	}
	at := func(i int) uint32 {
		if i < len(cps) {
			return cps[i]
		}
		return eof
	}
	nameAt := func(from int) (int, string, bool) {
		for j := from; j < len(cps); j++ {
			if cps[j] == '>' {
				return j, cpString(cps[from:j]), true
			}
		}
		return 0, "", false
	}

	// Leave a pattern without \k as it is.
	hasK := false
	for i := 0; i+1 < len(cps); i++ {
		hasK = hasK || cps[i] == '\\' && cps[i+1] == 'k'
	}
	if !hasK {
		return nil, false
	}

	// Collect the references and each name's group numbers, outside classes.
	groups := map[string][]int{}
	var refs []ref
	i, depth, count := 0, 0, 0
	for i < len(cps) {
		switch c := cps[i]; {
		case c == '\\':
			if at(i+1) == 'k' && depth == 0 && at(i+2) == '<' {
				if end, name, ok := nameAt(i + 3); ok {
					refs = append(refs, ref{i, end + 1, name})
				}
			}
			i += 2
			continue
		case c == '[' && (depth == 0 || nestedClasses):
			depth++
		case c == ']' && depth > 0:
			depth--
		case c == '(' && depth == 0:
			if at(i+1) != '?' {
				count++
			} else if at(i+2) == '<' && at(i+3) != '=' && at(i+3) != '!' {
				if _, name, ok := nameAt(i + 3); ok {
					count++
					groups[name] = append(groups[name], count)
				}
			}
		}
		i++
	}

	// Replace each reference to a repeated name with references to all its groups.
	var out []uint32
	last := 0
	for _, r := range refs {
		idx := groups[r.name]
		if len(idx) < 2 {
			continue
		}
		out = append(out, cps[last:r.start]...)
		out = append(out, '(', '?', ':')
		for _, g := range idx {
			out = append(out, '\\')
			for _, d := range strconv.Itoa(g) {
				out = append(out, uint32(d))
			}
		}
		out = append(out, ')')
		last = r.end
	}
	if last == 0 {
		return nil, false
	}
	return append(out, cps[last:]...), true
}

// cpString spells code points as a string; a surrogate becomes U+FFFD, as
// Rust's chars never hold one.
func cpString(cps []uint32) string {
	var b strings.Builder
	for _, c := range cps {
		b.WriteRune(rune(c))
	}
	return b.String()
}

// Unanchored returns re matching anywhere, as if without the sticky flag:
// re itself when it is not sticky, which a Regex never changes, otherwise
// a copy.
func (re *Regex) Unanchored() *Regex {
	if !re.sticky {
		return re
	}
	cp := *re
	cp.sticky = false
	return &cp
}

// WTF-8 spells a lone surrogate as a three byte sequence led by 0xED with a
// second byte of at least 0xA0, which UTF-8 decoding rejects.
const (
	wtf8SurrogateLead   = 0xED
	wtf8SurrogateSecond = 0xA0
	surrogateMin        = 0xD800
)

// decodeWTF8 decodes the first code point of s, including a lone surrogate,
// and returns it with its size in bytes.
func decodeWTF8(s string) (rune, int) {
	if len(s) >= 3 && s[0] == wtf8SurrogateLead && s[1] >= wtf8SurrogateSecond &&
		s[1]&0xC0 == 0x80 && s[2]&0xC0 == 0x80 {
		return surrogateMin | rune(s[1]&0x1F)<<6 | rune(s[2]&0x3F), 3
	}
	return utf8.DecodeRuneInString(s)
}
