// Command gentables writes regex/tables.go from the Unicode tables of the
// regress crate, the regex engine psychoscript runs, so isojs answers every
// property escape and case fold exactly as psychoscript does.
//
// Usage: go run ./regex/gentables <regress>/src/unicodetables.rs | gofmt > regex/tables.go
//
// The source is regress 0.12.0's generated unicodetables.rs. The command
// reads its interval constants, its string set statics, its two fold tables
// and the match arms that map property names and aliases to them.
package main

import (
	"bufio"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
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
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: gentables <unicodetables.rs>")
		os.Exit(2)
	}
	t, err := read(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := write(t, os.Stdout); err != nil {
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

// write emits the Go source.
func write(t *tables, out *os.File) error {
	// Write the header, then each table.
	w := bufio.NewWriter(out)
	defer w.Flush()
	fmt.Fprintln(w, "// Code generated by regex/gentables from regress 0.12.0 src/unicodetables.rs. DO NOT EDIT.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "package regex")
	fmt.Fprintln(w)

	// The alias maps.
	maps := []struct{ name, doc, fromStr, ranges string }{
		{"binaryProperties", "maps a binary property name or alias to its code point intervals.", "unicode_property_binary_from_str", "binary_property_ranges"},
		{
			"generalCategories",
			"maps a General_Category value or alias to its code point intervals.",
			"unicode_property_value_general_category_from_str",
			"general_category_property_value_ranges",
		},
		{"scripts", "maps a Script value or alias to its code point intervals.", "unicode_property_value_script_from_str", "script_value_ranges"},
		{
			"scriptExtensions",
			"maps a Script_Extensions value or alias to its code point intervals.",
			"unicode_property_value_script_from_str",
			"script_extensions_value_ranges",
		},
		{"stringProperties", "maps a property of strings to its strings, in source order.", "unicode_string_property_from_str", "string_property_sets"},
	}
	used := map[string]bool{}
	for _, m := range maps {
		aliases, err := t.lookup(m.fromStr, m.ranges)
		if err != nil {
			return err
		}
		keys := make([]string, 0, len(aliases))
		for k := range aliases {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		typ := "[]uint32"
		if m.name == "stringProperties" {
			typ = "[][]uint32"
		}
		fmt.Fprintf(w, "// %s %s\nvar %s = map[string]%s{\n", m.name, m.doc, m.name, typ)
		for _, k := range keys {
			c := aliases[k]
			used[c] = true
			fmt.Fprintf(w, "\t%q: %s,\n", k, goName(c))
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

// joinU formats values separated by commas.
func joinU(vs []uint32) string {
	parts := make([]string, len(vs))
	for i, v := range vs {
		parts[i] = strconv.FormatUint(uint64(v), 10)
	}
	return strings.Join(parts, ", ")
}
