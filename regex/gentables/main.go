// Command gentables writes regex/tables.go from the Unicode tables of the
// regress crate, the regex engine psychoscript runs, so isojs answers every
// property escape and case fold exactly as psychoscript does.
//
// Usage: go run ./regex/gentables <regress>/src/unicodetables.rs regex/stddigests_test.go | gofmt > regex/tables.go
//
// The source is regress 0.12.0's generated unicodetables.rs. The command
// reads its interval constants, its string set statics, its two fold tables
// and the match arms that map property names and aliases to them.
//
// regex/stdprops.go answers General_Category, Script and most binary
// properties from the Go unicode package, so for those names the command
// writes only scriptAliases and an FNV-64a digest of regress's intervals
// (stdDigests), which TestStdPropsMatchRegress holds the unicode package to.
// The digests are only read by tests, so they go to the second argument, a
// test file, and the program never builds them.
//
// Tables read by key are sorted table.Entry slices rather than maps, so the
// linker lays them out as data and the package init does no work for them.
// It must run with a Go release whose unicode.Version equals regress's.
package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"go/format"
	"hash/fnv"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

var (
	// reConstStart opens an interval or fold constant.
	reConstStart = regexp.MustCompile(`^(?:pub\(crate\) )?const ([A-Z0-9_]+): \[(Interval|FoldRange); \d+\] = \[$`)
	// reSetStart opens a string set static.
	reSetStart = regexp.MustCompile(`^static ([A-Z0-9_]+): &\[&\[u32\]; \d+\] = &\[$`)
	// reConstLine reads an interval constant written on one line.
	reConstLine = regexp.MustCompile(`^(?:pub\(crate\) )?const ([A-Z0-9_]+): \[Interval; \d+\] = \[(Interval::new.*)\];$`)
	// reInterval reads one interval.
	reInterval = regexp.MustCompile(`Interval::new\((\d+), (\d+)\)`)
	// reFold reads one fold range.
	reFold = regexp.MustCompile(`FoldRange::from\((0x[0-9A-Fa-f]+|\d+), (\d+), (-?\d+), (\d+)\)`)
	// reSeq reads one string of a string set.
	reSeq = regexp.MustCompile(`&\[([0-9, ]+)\]`)
	// reFnStart opens a function.
	reFnStart = regexp.MustCompile(`^pub(?:\(crate\))? fn ([a-z0-9_]+)\(`)
	// reBodyRef reads the constant a ranges or sets function returns.
	reBodyRef = regexp.MustCompile(`^\s*&?([A-Z0-9_]+)(?:\.as_slice\(\))?$`)
	// reArm reads one match arm of a lookup function.
	reArm = regexp.MustCompile(`^\s*(.+?) => (.+?),$`)
	// reCallOrRef reads an arm's value: Some(Variant), fn_name() or &CONST.
	reCallOrRef = regexp.MustCompile(`^(?:Some\((\w+)\)|(\w+)\(\)|&(\w+))$`)
)

// tables is everything read from the source.
type tables struct {
	intervals map[string][]uint32
	folds     map[string][][4]int64
	sets      map[string][][]uint32
	// fnConst maps a ranges or sets function to the constant it returns.
	fnConst map[string]string
	// arms maps a lookup function to its arms, pattern to value, in order.
	arms map[string][][2]string
	// order lists constants in source order.
	order []string
}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: gentables <unicodetables.rs> <stddigests_test.go>")
		os.Exit(2)
	}
	t, err := read(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := write(t, os.Stdout, os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// read parses the Rust source into tables.
func read(path string) (*tables, error) {
	// Open the source and the tables it fills.
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	t := &tables{
		intervals: map[string][]uint32{},
		folds:     map[string][][4]int64{},
		sets:      map[string][][]uint32{},
		fnConst:   map[string]string{},
		arms:      map[string][][2]string{},
	}

	// Scan the source line by line, tracking the constant or function it is in.
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	var (
		cur, kind, fn string
		pending       string
		depth         int
	)
	carry := ""
	for sc.Scan() {
		// rustfmt wraps a long declaration after its '='; rejoin it.
		line := carry + sc.Text()
		carry = ""
		if strings.HasPrefix(strings.TrimSpace(line), "const ") || strings.HasPrefix(line, "pub(crate) const ") {
			if strings.HasSuffix(line, " =") {
				carry = line + " "
				continue
			}
		}
		if strings.HasPrefix(line, "const ") || strings.HasPrefix(line, "pub(crate) const ") {
			line = strings.Replace(line, "=     [", "= [", 1)
		}
		switch {
		case cur != "":
			// Inside a constant: collect its entries until it closes.
			if line == "];" {
				cur = ""
				continue
			}
			switch kind {
			case "Interval":
				m := reInterval.FindStringSubmatch(line)
				if m == nil {
					return nil, fmt.Errorf("bad interval line in %s: %q", cur, line)
				}
				t.intervals[cur] = append(t.intervals[cur], atou(m[1]), atou(m[2]))
			case "FoldRange":
				m := reFold.FindStringSubmatch(line)
				if m == nil {
					return nil, fmt.Errorf("bad fold line in %s: %q", cur, line)
				}
				var fr [4]int64
				for i := range fr {
					v, err := strconv.ParseInt(m[i+1], 0, 64)
					if err != nil {
						return nil, err
					}
					fr[i] = v
				}
				t.folds[cur] = append(t.folds[cur], fr)
			case "Set":
				// A long string spans lines: "&[", its values, "],".
				if strings.TrimSpace(line) == "&[" {
					pending = "&["
					continue
				}
				if pending != "" {
					if strings.TrimSpace(line) != "]," {
						pending += strings.TrimSpace(line) + " "
						continue
					}
					line = strings.TrimSuffix(strings.TrimSpace(pending), ",") + "]"
					pending = ""
				}
				m := reSeq.FindStringSubmatch(line)
				if m == nil {
					return nil, fmt.Errorf("bad set line in %s: %q", cur, line)
				}
				var seq []uint32
				for _, s := range strings.Split(m[1], ", ") {
					seq = append(seq, atou(s))
				}
				t.sets[cur] = append(t.sets[cur], seq)
			}
		case fn != "":
			// Inside a function: note its returned constant or its arms.
			if line == "}" {
				fn = ""
				continue
			}
			if strings.Contains(line, "match ") {
				depth++
				continue
			}
			if m := reArm.FindStringSubmatch(line); m != nil && depth > 0 {
				t.arms[fn] = append(t.arms[fn], [2]string{m[1], m[2]})
				continue
			}
			if m := reBodyRef.FindStringSubmatch(line); m != nil {
				t.fnConst[fn] = m[1]
			}
		default:
			if m := reConstLine.FindStringSubmatch(line); m != nil {
				// A short constant fits on its line.
				t.order = append(t.order, m[1])
				for _, iv := range reInterval.FindAllStringSubmatch(m[2], -1) {
					t.intervals[m[1]] = append(t.intervals[m[1]], atou(iv[1]), atou(iv[2]))
				}
				continue
			}
			if m := reConstStart.FindStringSubmatch(line); m != nil {
				cur, kind = m[1], m[2]
				t.order = append(t.order, cur)
				continue
			}
			if m := reSetStart.FindStringSubmatch(line); m != nil {
				cur, kind = m[1], "Set"
				t.order = append(t.order, cur)
				continue
			}
			if m := reFnStart.FindStringSubmatch(line); m != nil {
				fn, depth = m[1], 0
			}
		}
	}
	return t, sc.Err()
}

// atou parses a decimal uint32, panicking on malformed generator input.
func atou(s string) uint32 {
	v, err := strconv.ParseUint(strings.TrimSpace(s), 10, 32)
	if err != nil {
		panic(err)
	}
	return uint32(v)
}

// lookup resolves a lookup function into alias to constant: fromStr maps
// aliases to variants, ranges maps variants to a function or constant.
func (t *tables) lookup(fromStr, ranges string) (map[string]string, error) {
	// Map each match arm's name to the constant it returns.
	variant := map[string]string{}
	for _, arm := range t.arms[ranges] {
		m := reCallOrRef.FindStringSubmatch(arm[1])
		if m == nil {
			return nil, fmt.Errorf("%s: bad arm value %q", ranges, arm[1])
		}
		switch {
		case m[2] != "":
			c, ok := t.fnConst[m[2]]
			if !ok {
				return nil, fmt.Errorf("%s: unknown function %s", ranges, m[2])
			}
			variant[arm[0]] = c
		case m[3] != "":
			variant[arm[0]] = m[3]
		}
	}
	out := map[string]string{}
	for _, arm := range t.arms[fromStr] {
		if arm[0] == "_" {
			continue
		}
		m := reCallOrRef.FindStringSubmatch(arm[1])
		if m == nil || m[1] == "" {
			return nil, fmt.Errorf("%s: bad arm value %q", fromStr, arm[1])
		}
		c, ok := variant[m[1]]
		if !ok {
			return nil, fmt.Errorf("%s: unknown variant %s", fromStr, m[1])
		}
		for _, alias := range strings.Split(arm[0], " | ") {
			out[strings.Trim(alias, `"`)] = c
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s: no aliases", fromStr)
	}
	return out, nil
}

// goName turns a constant name into the Go variable holding it.
func goName(c string) string {
	var b strings.Builder
	b.WriteString("tab")
	for _, part := range strings.Split(strings.ToLower(c), "_") {
		if part == "" {
			continue
		}
		b.WriteString(strings.ToUpper(part[:1]) + part[1:])
	}
	return b.String()
}

// generatedHeader opens each file gentables writes.
const generatedHeader = "// Code generated by regex/gentables from regress 0.12.0 src/unicodetables.rs. DO NOT EDIT.\n\npackage regex\n"

// write emits the Go source of the tables to out and the digests to the
// test file at digestPath.
func write(t *tables, out *os.File, digestPath string) error {
	// Write the header, then each table.
	w := bufio.NewWriter(out)
	defer w.Flush()
	fmt.Fprint(w, generatedHeader+"\n")
	fmt.Fprintln(w, `import "github.com/aperturerobotics/isojs/internal/table"`)
	fmt.Fprintln(w)

	// Choose what to emit, then write the alias table and the digest file.
	p, err := newPlan(t)
	if err != nil {
		return err
	}
	writeStringTable(w, "scriptAliases", "maps a Script value's four letter alias to its long name.", p.scriptAliases)
	if err := writeDigests(digestPath, p.digests); err != nil {
		return err
	}

	// The alias maps the unicode package cannot answer.
	maps := []struct {
		name, doc string
		aliases   map[string]string
	}{
		{"binaryProperties", "maps a binary property name or alias the unicode package lacks to its code point intervals.", p.bin},
		{"scriptExtensions", "maps a Script_Extensions value or alias whose code points differ from its Script's to its code point intervals.", p.scx},
		{"stringProperties", "maps a property of strings to its strings, in source order.", p.strs},
	}
	used := map[string]bool{}
	for _, m := range maps {
		typ := "[]uint32"
		if m.name == "stringProperties" {
			typ = "[][]uint32"
		}
		fmt.Fprintf(w, "// %s %s\nvar %s = []table.Entry[string, %s]{\n", m.name, m.doc, m.name, typ)
		for _, k := range sortedKeys(m.aliases) {
			c := m.aliases[k]
			used[c] = true
			fmt.Fprintf(w, "\t{Key: %q, Val: %s},\n", k, goName(c))
		}
		fmt.Fprintln(w, "}")
		fmt.Fprintln(w)
	}

	// The fold tables.
	for _, f := range []struct{ c, name, doc string }{
		{"FOLDS", "folds", "lists the simple case folds, sorted by first code point."},
		{"TO_UPPERCASE", "toUppercase", "lists the simple uppercase mappings, sorted by first code point."},
	} {
		frs, ok := t.folds[f.c]
		if !ok {
			return fmt.Errorf("missing %s", f.c)
		}
		fmt.Fprintf(w, "// %s %s\nvar %s = []foldRange{\n", f.name, f.doc, f.name)
		for _, fr := range frs {
			fmt.Fprintf(w, "\t{0x%X, %d, %d, %d},\n", fr[0], fr[1], fr[2], fr[3])
		}
		fmt.Fprintln(w, "}")
		fmt.Fprintln(w)
	}

	// The constants the maps use, packed as first and last pairs.
	for _, c := range t.order {
		if !used[c] {
			continue
		}
		if seqs, ok := t.sets[c]; ok {
			fmt.Fprintf(w, "// %s holds the strings of %s.\nvar %s = [][]uint32{\n", goName(c), c, goName(c))
			for _, s := range seqs {
				fmt.Fprintf(w, "\t{%s},\n", joinU(s))
			}
			fmt.Fprintln(w, "}")
			fmt.Fprintln(w)
			continue
		}
		ivs := t.intervals[c]
		fmt.Fprintf(w, "// %s holds the intervals of %s as first, last pairs.\nvar %s = []uint32{\n", goName(c), c, goName(c))
		for i := 0; i < len(ivs); i += 16 {
			end := min(i+16, len(ivs))
			fmt.Fprintf(w, "\t%s,\n", joinU(ivs[i:end]))
		}
		fmt.Fprintln(w, "}")
		fmt.Fprintln(w)
	}
	return nil
}

// plan is what write emits: the alias maps the unicode package cannot answer,
// and for the names it can, digests and script aliases.
type plan struct {
	// bin, scx and strs map names to the constants still emitted.
	bin, scx, strs map[string]string
	// digests maps kind:name to the digest of regress's intervals.
	digests map[string]uint64
	// scriptAliases maps a short Script alias to its unicode.Scripts name.
	scriptAliases map[string]string
}

// newPlan resolves the alias maps and splits off the names the unicode
// package answers.
func newPlan(t *tables) (*plan, error) {
	// Resolve every alias map.
	maps := map[string]map[string]string{}
	for _, l := range [][3]string{
		{"gc", "unicode_property_value_general_category_from_str", "general_category_property_value_ranges"},
		{"sc", "unicode_property_value_script_from_str", "script_value_ranges"},
		{"scx", "unicode_property_value_script_from_str", "script_extensions_value_ranges"},
		{"bin", "unicode_property_binary_from_str", "binary_property_ranges"},
		{"strs", "unicode_string_property_from_str", "string_property_sets"},
	} {
		m, err := t.lookup(l[1], l[2])
		if err != nil {
			return nil, err
		}
		maps[l[0]] = m
	}
	p := &plan{bin: maps["bin"], scx: maps["scx"], strs: maps["strs"], digests: map[string]uint64{}}

	// Digest every General_Category and Script name.
	for _, kind := range []string{"gc", "sc"} {
		for k, c := range maps[kind] {
			p.digests[kind+":"+k] = digest(t.intervals[c])
		}
	}

	// Move the derived binary properties to digests.
	if err := p.splitBinary(t); err != nil {
		return nil, err
	}

	// Keep only Script_Extensions that differ from their Script.
	for k, c := range p.scx {
		if c == maps["sc"][k] {
			delete(p.scx, k)
		}
	}

	// Name each Script alias's long name.
	var err error
	p.scriptAliases, err = scriptAliases(maps["sc"])
	return p, err
}

// splitBinary moves every alias of a stdBinaryNames property from bin to
// digests.
func (p *plan) splitBinary(t *tables) error {
	// Find the constants the derived properties use.
	std := map[string]bool{}
	for long := range stdBinaryNames {
		c, ok := p.bin[long]
		if !ok {
			return fmt.Errorf("binary property %s missing", long)
		}
		std[c] = true
	}

	// Move every alias of those constants.
	for k, c := range p.bin {
		if std[c] {
			p.digests["bin:"+k] = digest(t.intervals[c])
			delete(p.bin, k)
		}
	}
	return nil
}

// scriptAliases maps each Script name in sc that unicode.Scripts lacks to
// the name it has for the same constant. Unknown has no table there and
// stands for itself.
func scriptAliases(sc map[string]string) (map[string]string, error) {
	// Name each constant by its unicode.Scripts key.
	long := map[string]string{}
	for k, c := range sc {
		if _, ok := unicode.Scripts[k]; ok || k == "Unknown" {
			long[c] = k
		}
	}

	// Point every other name at it.
	out := map[string]string{}
	for k, c := range sc {
		l, ok := long[c]
		if !ok {
			return nil, fmt.Errorf("script %s has no long name in unicode.Scripts", k)
		}
		if l != k {
			out[k] = l
		}
	}
	return out, nil
}

// writeDigests writes stdDigests to the test file at path.
func writeDigests(path string, digests map[string]uint64) error {
	// Write one digest per kind:name, sorted.
	var b bytes.Buffer
	fmt.Fprint(&b, generatedHeader+"\n")
	fmt.Fprintln(&b, "// stdDigests holds the FNV-64a digest of regress's intervals for each")
	fmt.Fprintln(&b, "// property name regex/stdprops.go answers, keyed kind:name.")
	fmt.Fprintln(&b, "var stdDigests = map[string]uint64{")
	for _, k := range sortedKeys(digests) {
		fmt.Fprintf(&b, "\t%q: 0x%016x,\n", k, digests[k])
	}
	fmt.Fprintln(&b, "}")

	// Format the source and write the file.
	src, err := format.Source(b.Bytes())
	if err != nil {
		return err
	}
	return os.WriteFile(path, src, 0o644)
}

// writeStringTable writes a sorted []table.Entry[string, string] variable.
func writeStringTable(w *bufio.Writer, name, doc string, m map[string]string) {
	fmt.Fprintf(w, "// %s %s\nvar %s = []table.Entry[string, string]{\n", name, doc, name)
	for _, k := range sortedKeys(m) {
		fmt.Fprintf(w, "\t{Key: %q, Val: %q},\n", k, m[k])
	}
	fmt.Fprintln(w, "}")
	fmt.Fprintln(w)
}

// stdBinaryNames lists, by long name, the binary properties regex/stdprops.go
// derives from the unicode package.
var stdBinaryNames = map[string]bool{
	"ASCII": true, "ASCII_Hex_Digit": true, "Alphabetic": true, "Any": true,
	"Assigned": true, "Bidi_Control": true, "Cased": true, "Dash": true,
	"Default_Ignorable_Code_Point": true, "Deprecated": true, "Diacritic": true,
	"Extender": true, "Grapheme_Base": true, "Grapheme_Extend": true,
	"Hex_Digit": true, "IDS_Binary_Operator": true, "IDS_Trinary_Operator": true,
	"ID_Continue": true, "ID_Start": true, "Ideographic": true,
	"Join_Control": true, "Logical_Order_Exception": true, "Lowercase": true,
	"Math": true, "Noncharacter_Code_Point": true, "Pattern_Syntax": true,
	"Pattern_White_Space": true, "Quotation_Mark": true, "Radical": true,
	"Regional_Indicator": true, "Sentence_Terminal": true, "Soft_Dotted": true,
	"Terminal_Punctuation": true, "Unified_Ideograph": true, "Uppercase": true,
	"Variation_Selector": true, "White_Space": true,
}

// digest returns the FNV-64a digest of first, last pairs after merging
// adjacent intervals, each value written little endian.
func digest(pairs []uint32) uint64 {
	// Merge adjacent intervals so the digest matches a normalized cpSet.
	var merged []uint32
	for i := 0; i+1 < len(pairs); i += 2 {
		if n := len(merged); n > 0 && merged[n-1]+1 >= pairs[i] {
			merged[n-1] = max(merged[n-1], pairs[i+1])
			continue
		}
		merged = append(merged, pairs[i], pairs[i+1])
	}
	h := fnv.New64a()
	var b [4]byte
	for _, v := range merged {
		binary.LittleEndian.PutUint32(b[:], v)
		h.Write(b[:])
	}
	return h.Sum64()
}

// sortedKeys returns m's keys in order.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// joinU formats values separated by commas.
func joinU(vs []uint32) string {
	parts := make([]string, len(vs))
	for i, v := range vs {
		parts[i] = strconv.FormatUint(uint64(v), 10)
	}
	return strings.Join(parts, ", ")
}
