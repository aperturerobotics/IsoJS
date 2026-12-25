package strbuiltin

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/aperturerobotics/isojs/locale"
	jsvm "github.com/aperturerobotics/isojs/vm"
)

// lLocaleCompare collates with ICU4X as psychoscript's localeCompare does
// with its built-in locale data: the root collation without locales and
// options, else the first tag's collator with the resolved options.
func lLocaleCompare(v *jsvm.Vm, _ jsvm.Conversions, _ jsvm.Value, s string, args []jsvm.Value) (jsvm.Value, error) {
	// Read the other string, then the locales and options.
	other, err := ltext(v, jsvm.Arg(args, 0))
	if err != nil {
		return jsvm.UndefVal(), err
	}
	tags, opts, err := liveCollatorArgs(v, args)
	if err != nil {
		return jsvm.UndefVal(), err
	}

	// The collator reads UTF-16, which goes in buffers kept between calls.
	p := collated.Get().(*unitPair)
	p.a, p.b = appendUnits(p.a[:0], s), appendUnits(p.b[:0], other)
	order := locale.Collate(p.a, p.b, tags, opts)
	p.release()
	return jsvm.NumVal(float64(order)), nil
}

// unitPair is the UTF-16 text of the two strings localeCompare orders.
type unitPair struct{ a, b []uint16 }

// release returns p to collated, without its buffers when they hold more than
// builderMax bytes, two for each UTF-16 unit.
func (p *unitPair) release() {
	if 2*(cap(p.a)+cap(p.b)) > builderMax {
		p.a, p.b = nil, nil
	}
	collated.Put(p)
}

// collated keeps unitPairs between calls, as a sort makes one per comparison.
var collated = sync.Pool{New: func() any { return new(unitPair) }}

// liveCollatorArgs reads a localeCompare call's locales and options as
// psychoscript's collator_options does, with nil options when both are
// undefined. Every tag and option is read, through getters, before any
// converts to a primitive with the string hint; an object numeric or
// ignorePunctuation reads as true unconverted. A locales value that is
// neither an object nor a string gives no tags. psychoscript also passes
// module namespace objects by as non-objects; scripts never have them.
func liveCollatorArgs(v *jsvm.Vm, args []jsvm.Value) ([]string, *locale.CollatorOptions, error) {
	// Nothing to resolve without locales and options; null is an error.
	locales, options := jsvm.Arg(args, 1), jsvm.Arg(args, 2)
	if locales.Kind == jsvm.KindUndef && options.Kind == jsvm.KindUndef {
		return nil, nil, nil
	}
	if locales.Kind == jsvm.KindNull || options.Kind == jsvm.KindNull {
		return nil, nil, v.ThrowTypeError(
			"String.localeCompare cannot take null locales or options; pass undefined for the defaults.")
	}

	// Read the locale list's elements, then the options.
	var values []jsvm.Value
	if locales.Kind == jsvm.KindObj {
		read, err := liveLocaleList(v, locales)
		if err != nil {
			return nil, nil, err
		}
		values = read
	}
	tagCount := len(values)
	if options.Kind == jsvm.KindObj {
		for i, key := range collatorOptionKeys {
			val, err := v.Get(options.Obj(), v.Atoms.Intern(key))
			if err != nil {
				return nil, nil, err
			}
			if (i == optNumeric || i == optIgnorePunctuation) && val.Kind == jsvm.KindObj {
				val = jsvm.BoolValue(true)
			}
			values = append(values, val)
		}
	}

	// Convert everything read to primitives in one pass.
	for i, val := range values {
		var err error
		if values[i], err = v.ToPrimitive(val, jsvm.HintString); err != nil {
			return nil, nil, err
		}
	}

	// Split the tags from the options and resolve them.
	tags := values[:tagCount]
	if locales.Kind == jsvm.KindStr {
		tags = []jsvm.Value{locales}
	}
	opts := make([]jsvm.Value, optCount)
	if options.Kind == jsvm.KindObj {
		copy(opts, values[tagCount:])
	}
	return liveResolveCollator(v, tags, opts)
}

// liveLocaleList reads every index of an array-like locale list below its
// length, which must be within psychoscript's array limit.
func liveLocaleList(v *jsvm.Vm, list jsvm.Value) ([]jsvm.Value, error) {
	// Read the length: a positive number truncated, else zero.
	n, err := v.Get(list.Obj(), v.Atoms.Intern("length"))
	if err != nil {
		return nil, err
	}
	length := 0.0
	if n.Kind == jsvm.KindNum && n.Num > 0 && !math.IsNaN(n.Num) {
		length = math.Trunc(n.Num)
	}
	if length > float64(v.MaxArrayLength()) {
		return nil, v.ThrowRangeError("Invalid array length")
	}

	// Read each index, present or not.
	values := make([]jsvm.Value, 0, int(length))
	for i := 0; i < int(length); i++ {
		item, err := v.Get(list.Obj(), v.Atoms.Intern(strconv.Itoa(i)))
		if err != nil {
			return nil, err
		}
		values = append(values, item)
	}
	return values, nil
}

// liveResolveCollator validates the tags and resolves the options as
// psychoscript's resolve_collator does.
func liveResolveCollator(v *jsvm.Vm, tagValues, opts []jsvm.Value) ([]string, *locale.CollatorOptions, error) {
	// Every tag must be a string and a well-formed language tag.
	rangeErr := func(msg string) error { return v.ThrowRangeError("String.localeCompare: " + msg) }
	tags := make([]string, 0, len(tagValues))
	for _, t := range tagValues {
		if t.Kind != jsvm.KindStr {
			return nil, nil, v.ThrowTypeError("String.localeCompare: locale value must be a string or object")
		}
		tag, err := ltext(v, t)
		if err != nil {
			return nil, nil, err
		}
		if !isValidLanguageTag(tag) {
			return nil, nil, rangeErr("invalid language tag: " + tag)
		}
		tags = append(tags, tag)
	}

	// choose reads option i as text restricted to allowed values.
	text := func(x jsvm.Value) (*string, error) {
		if x.Kind == jsvm.KindUndef {
			return nil, nil
		}
		s, err := ltext(v, x)
		return &s, err
	}
	choose := func(i int, allowed ...string) (*string, error) {
		// Accept an absent or allowed value; else name the allowed ones.
		t, err := text(opts[i])
		if err != nil || t == nil || slices.Contains(allowed, *t) {
			return t, err
		}
		quoted := make([]string, len(allowed))
		for j, a := range allowed {
			quoted[j] = strconv.Quote(a)
		}
		said := strings.Join(quoted, " or ")
		if len(quoted) > 2 {
			said = strings.Join(quoted[:len(quoted)-1], ", ") + ", or " + quoted[len(quoted)-1]
		}
		return nil, rangeErr(collatorOptionKeys[i] + " must be either " + said)
	}

	// Read the options in order, each failing before the next reads.
	usage, err := choose(optUsage, "sort", "search")
	if err != nil {
		return nil, nil, err
	}
	if _, err := choose(optLocaleMatcher, "lookup", "best fit"); err != nil {
		return nil, nil, err
	}

	// The collation must be well formed; case first and sensitivity must
	// be allowed values.
	collation, err := text(opts[optCollation])
	if err != nil {
		return nil, nil, err
	}
	if collation != nil && !isWellFormedCollation(*collation) {
		return nil, nil, rangeErr("collation is not a well-formed collation value")
	}
	caseFirst, err := choose(optCaseFirst, "upper", "lower", "false")
	if err != nil {
		return nil, nil, err
	}
	sensitivity, err := choose(optSensitivity, "base", "accent", "case", "variant")
	if err != nil {
		return nil, nil, err
	}

	// Map the validated values.
	o := &locale.CollatorOptions{
		Collation:         collation,
		IgnorePunctuation: opts[optIgnorePunctuation].Kind != jsvm.KindUndef && v.Truthy(opts[optIgnorePunctuation]),
	}
	if opts[optNumeric].Kind != jsvm.KindUndef {
		n := v.Truthy(opts[optNumeric])
		o.Numeric = &n
	}
	if usage != nil && *usage == "search" {
		o.Usage = locale.UsageSearch
	}
	if caseFirst != nil {
		cf := map[string]locale.CaseFirst{"upper": locale.CaseFirstUpper, "lower": locale.CaseFirstLower, "false": locale.CaseFirstFalse}[*caseFirst]
		o.CaseFirst = &cf
	}
	if sensitivity != nil {
		sv := map[string]locale.Sensitivity{
			"base": locale.SensitivityBase, "accent": locale.SensitivityAccent, "case": locale.SensitivityCase, "variant": locale.SensitivityVariant,
		}[*sensitivity]
		o.Sensitivity = &sv
	}
	return tags, o, nil
}
