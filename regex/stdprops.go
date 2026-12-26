package regex

import (
	"sync"
	"unicode"

	"github.com/aperturerobotics/isojs/internal/table"
)

// stdprops.go answers the property escapes the Go unicode package covers:
// every General_Category value, every Script value, and the binary properties
// UCD lists in PropList.txt or derives from it by a fixed formula
// (DerivedCoreProperties.txt). It needs Go's Unicode version to equal the one
// regress 0.12.0, psychoscript's regex engine, was generated from (17.0.0);
// TestStdPropsMatchRegress holds every answer to regress's.

// rangeTableCount counts intervals yielded by t before adjacent merging.
func rangeTableCount(t *unicode.RangeTable) int {
	n := 0
	for _, r := range t.R16 {
		if r.Stride == 1 {
			n++
		} else {
			n += int((uint32(r.Hi)-uint32(r.Lo))/uint32(r.Stride)) + 1
		}
	}
	for _, r := range t.R32 {
		if r.Stride == 1 {
			n++
		} else {
			n += int((r.Hi-r.Lo)/r.Stride) + 1
		}
	}
	return n
}

// appendSortedInterval appends iv onto a sorted, disjoint interval slice,
// merging with the tail when adjacent or overlapping.
func appendSortedInterval(ivs []interval, iv interval) []interval {
	if k := len(ivs); k > 0 && iv.first <= ivs[k-1].last+1 {
		if iv.last > ivs[k-1].last {
			ivs[k-1].last = iv.last
		}
		return ivs
	}
	return append(ivs, iv)
}

// setOf returns the union of tables as a cpSet.
func setOf(tables ...*unicode.RangeTable) cpSet {
	if len(tables) == 0 {
		return cpSet{}
	}
	total := 0
	for _, t := range tables {
		total += rangeTableCount(t)
	}
	ivs := make([]interval, 0, total)
	t0 := tables[0]
	for _, r := range t0.R16 {
		lo, hi, stride := uint32(r.Lo), uint32(r.Hi), uint32(r.Stride)
		if stride == 1 {
			ivs = appendSortedInterval(ivs, interval{lo, hi})
		} else {
			for cp := lo; cp <= hi; cp += stride {
				ivs = appendSortedInterval(ivs, interval{cp, cp})
			}
		}
	}
	for _, r := range t0.R32 {
		if r.Stride == 1 {
			ivs = appendSortedInterval(ivs, interval{r.Lo, r.Hi})
		} else {
			for cp := r.Lo; cp <= r.Hi; cp += r.Stride {
				ivs = appendSortedInterval(ivs, interval{cp, cp})
			}
		}
	}
	s := cpSet{ivs: ivs}
	for _, t := range tables[1:] {
		for _, r := range t.R16 {
			addRange(&s, uint32(r.Lo), uint32(r.Hi), uint32(r.Stride))
		}
		for _, r := range t.R32 {
			addRange(&s, r.Lo, r.Hi, r.Stride)
		}
	}
	return s
}

// addRange adds lo through hi stepping by stride.
func addRange(s *cpSet, lo, hi, stride uint32) {
	if stride == 1 {
		s.add(interval{lo, hi})
		return
	}
	for cp := lo; cp <= hi; cp += stride {
		s.addOne(cp)
	}
}

// minus returns s without the code points of each of os.
func minus(s cpSet, os ...cpSet) cpSet {
	for _, o := range os {
		s.remove(o)
	}
	return s
}

// stdCategory resolves a General_Category value or alias.
func stdCategory(name string) (cpSet, bool) {
	if long, ok := unicode.CategoryAliases[name]; ok {
		name = long
	}
	t, ok := unicode.Categories[name]
	if !ok {
		return cpSet{}, false
	}
	return setOf(t), true
}

var (
	unknownScriptOnce sync.Once
	unknownScriptSet  cpSet
)

// stdScript resolves a Script value or its four letter alias. Unknown is
// every code point no script claims.
func stdScript(name string) (cpSet, bool) {
	// Resolve the alias, then Unknown, then the named script.
	if long, ok := table.Find(scriptAliases, name); ok {
		name = long
	}
	if name == "Unknown" {
		unknownScriptOnce.Do(func() {
			var all cpSet
			for _, t := range unicode.Scripts {
				for _, r := range t.R16 {
					addRange(&all, uint32(r.Lo), uint32(r.Hi), uint32(r.Stride))
				}
				for _, r := range t.R32 {
					addRange(&all, r.Lo, r.Hi, r.Stride)
				}
			}
			unknownScriptSet = all.inverted()
		})
		return unknownScriptSet.clone(), true
	}
	t, ok := unicode.Scripts[name]
	if !ok {
		return cpSet{}, false
	}
	return setOf(t), true
}

// binaryAliases maps a binary property's short alias to its long name,
// sorted by alias.
var binaryAliases = []table.Entry[string, string]{
	{Key: "AHex", Val: "ASCII_Hex_Digit"},
	{Key: "Alpha", Val: "Alphabetic"},
	{Key: "Bidi_C", Val: "Bidi_Control"},
	{Key: "DI", Val: "Default_Ignorable_Code_Point"},
	{Key: "Dep", Val: "Deprecated"},
	{Key: "Dia", Val: "Diacritic"},
	{Key: "Ext", Val: "Extender"},
	{Key: "Gr_Base", Val: "Grapheme_Base"},
	{Key: "Gr_Ext", Val: "Grapheme_Extend"},
	{Key: "Hex", Val: "Hex_Digit"},
	{Key: "IDC", Val: "ID_Continue"},
	{Key: "IDS", Val: "ID_Start"},
	{Key: "IDSB", Val: "IDS_Binary_Operator"},
	{Key: "IDST", Val: "IDS_Trinary_Operator"},
	{Key: "Ideo", Val: "Ideographic"},
	{Key: "Join_C", Val: "Join_Control"},
	{Key: "LOE", Val: "Logical_Order_Exception"},
	{Key: "Lower", Val: "Lowercase"},
	{Key: "NChar", Val: "Noncharacter_Code_Point"},
	{Key: "Pat_Syn", Val: "Pattern_Syntax"},
	{Key: "Pat_WS", Val: "Pattern_White_Space"},
	{Key: "QMark", Val: "Quotation_Mark"},
	{Key: "RI", Val: "Regional_Indicator"},
	{Key: "SD", Val: "Soft_Dotted"},
	{Key: "Term", Val: "Terminal_Punctuation"},
	{Key: "UIdeo", Val: "Unified_Ideograph"},
	{Key: "Upper", Val: "Uppercase"},
	{Key: "VS", Val: "Variation_Selector"},
	{Key: "space", Val: "White_Space"},
}

// stdBinary resolves a binary property or alias that the unicode package
// lists or that UCD derives from properties it lists.
func stdBinary(name string) (cpSet, bool) {
	// Resolve the alias, then a derived property, then a PropList one.
	if long, ok := table.Find(binaryAliases, name); ok {
		name = long
	}
	p := unicode.Properties
	switch name {
	case "Any":
		return cpSet{ivs: []interval{{0, codePointMax}}}, true
	case "ASCII":
		return cpSet{ivs: []interval{{0, 0x7F}}}, true
	case "Assigned":
		return setOf(unicode.Cn).inverted(), true
	case "Alphabetic":
		return setOf(unicode.L, unicode.Nl, p["Other_Alphabetic"]), true
	case "Lowercase":
		return setOf(unicode.Ll, p["Other_Lowercase"]), true
	case "Uppercase":
		return setOf(unicode.Lu, p["Other_Uppercase"]), true
	case "Cased":
		return setOf(unicode.Lu, unicode.Ll, unicode.Lt, p["Other_Lowercase"], p["Other_Uppercase"]), true
	case "Math":
		return setOf(unicode.Sm, p["Other_Math"]), true
	case "ID_Start":
		return stdIDStart(), true
	case "ID_Continue":
		s := stdIDStart()
		s.addSet(setOf(unicode.Mn, unicode.Mc, unicode.Nd, unicode.Pc, p["Other_ID_Continue"]))
		return minus(s, setOf(p["Pattern_Syntax"], p["Pattern_White_Space"])), true
	case "Grapheme_Extend":
		return setOf(unicode.Me, unicode.Mn, p["Other_Grapheme_Extend"]), true
	case "Grapheme_Base":
		ext, _ := stdBinary("Grapheme_Extend")
		return minus(setOf(unicode.C, unicode.Zl, unicode.Zp).inverted(), ext), true
	case "Default_Ignorable_Code_Point":
		return defaultIgnorable(), true
	}
	if !isPropListName(name) {
		return cpSet{}, false
	}
	t, ok := p[name]
	if !ok {
		return cpSet{}, false
	}
	return setOf(t), true
}

// stdIDStart derives ID_Start: letters, letter numbers and Other_ID_Start, less
// Pattern_Syntax and Pattern_White_Space.
func stdIDStart() cpSet {
	p := unicode.Properties
	s := setOf(unicode.L, unicode.Nl, p["Other_ID_Start"])
	return minus(s, setOf(p["Pattern_Syntax"], p["Pattern_White_Space"]))
}

// defaultIgnorable derives Default_Ignorable_Code_Point: Other_DICP, Cf and
// Variation_Selector, less White_Space, the interlinear annotation
// characters, the Egyptian format controls, the prepended concatenation
// marks and the Arabic letter mark exceptions the UCD names.
func defaultIgnorable() cpSet {
	p := unicode.Properties
	s := setOf(p["Other_Default_Ignorable_Code_Point"], unicode.Cf, p["Variation_Selector"])
	return minus(s,
		setOf(p["White_Space"], p["Prepended_Concatenation_Mark"]),
		cpSet{ivs: []interval{{0xFFF9, 0xFFFB}, {0x13430, 0x1343F}}},
	)
}

// isPropListName reports whether name is a PropList.txt property ECMAScript
// lets a pattern name directly, rather than an Other_* contributor the
// unicode package also lists.
func isPropListName(name string) bool {
	switch name {
	case "ASCII_Hex_Digit", "Bidi_Control", "Dash", "Deprecated", "Diacritic",
		"Extender", "Hex_Digit", "IDS_Binary_Operator", "IDS_Trinary_Operator",
		"Ideographic", "Join_Control", "Logical_Order_Exception",
		"Noncharacter_Code_Point", "Pattern_Syntax", "Pattern_White_Space",
		"Quotation_Mark", "Radical", "Regional_Indicator", "Sentence_Terminal",
		"STerm", "Soft_Dotted", "Terminal_Punctuation", "Unified_Ideograph",
		"Variation_Selector", "White_Space":
		return true
	}
	return false
}
