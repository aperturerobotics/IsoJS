package strbuiltin

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// Usage is the purpose a collator orders strings for.
type Usage int

const (
	// UsageSort orders strings for sorting.
	UsageSort Usage = iota
	// UsageSearch orders strings for matching.
	UsageSearch
)

// CaseFirst says which case a collator orders first, when set.
type CaseFirst int

const (
	// CaseFirstFalse uses the locale's default case order.
	CaseFirstFalse CaseFirst = iota
	// CaseFirstUpper orders upper case first.
	CaseFirstUpper
	// CaseFirstLower orders lower case first.
	CaseFirstLower
)

// Sensitivity is which differences between strings a collator reports.
type Sensitivity int

const (
	// SensitivityBase reports only base-letter differences.
	SensitivityBase Sensitivity = iota
	// SensitivityAccent also reports accents.
	SensitivityAccent
	// SensitivityCase also reports case.
	SensitivityCase
	// SensitivityVariant reports every difference.
	SensitivityVariant
)

// CollatorOptions are the resolved options of a localeCompare call that passed locales or options. Optional
// settings are nil when the call left them undefined.
type CollatorOptions struct {
	// Usage is whether the collator orders strings for sorting or for searching.
	Usage Usage
	// Collation is the requested collation, or nil when undefined.
	Collation *string
	// Numeric is whether digit runs compare by numeric value, or nil when
	// undefined.
	Numeric *bool
	// CaseFirst is which letter case orders first, or nil when undefined.
	CaseFirst *CaseFirst
	// Sensitivity is which differences between strings count as unequal, or nil
	// when undefined.
	Sensitivity *Sensitivity
	// IgnorePunctuation is whether punctuation is skipped when comparing.
	IgnorePunctuation bool
}

// CollatorProvider is a LocaleProvider that also honours collator options. When vm.Locale implements it,
// localeCompare calls CompareWithOptions instead of Compare; options is nil when the call passed neither locales nor
// options.
type CollatorProvider interface {
	LocaleProvider
	// CompareWithOptions compares a and b under the locale tags and options,
	// returning a negative, zero, or positive order.
	CompareWithOptions(a, b string, tags []string, options *CollatorOptions) (int, error)
}

// collatorOptionKeys are the options localeCompare reads, in the order it reads them.
var collatorOptionKeys = [...]string{
	"usage", "localeMatcher", "collation", "numeric", "caseFirst", "sensitivity", "ignorePunctuation",
}

// Positions of the options in collatorOptionKeys.
const (
	optUsage = iota
	optLocaleMatcher
	optCollation
	optNumeric
	optCaseFirst
	optSensitivity
	optIgnorePunctuation
	optCount
)

func sLocaleCompare(vm *VM, this Value, args []Value, callee ObjID) (Value, error) {
	return simple(vm, callee, this, args, []Hint{HintString}, func(vm *VM, s string, args []Value) (Value, error) {
		// Read the string to compare against and the optional locales and options.
		other, err := argStr(vm, "localeCompare", args, 0)
		if err != nil {
			return Undefined(), err
		}
		tags, options, err := collatorArgs(vm, args)
		if err != nil {
			return Undefined(), err
		}

		// Without a locale provider, order by the UTF-16 code units of the NFC
		// forms.
		if vm.Locale == nil {
			return NumberValue(float64(nfcOrder(s, other))), nil
		}

		// Compare through the provider, passing the options when it honours them.
		var order int
		if p, ok := vm.Locale.(CollatorProvider); ok {
			order, err = p.CompareWithOptions(s, other, tags, options)
		} else {
			order, err = vm.Locale.Compare(s, other, tags)
		}

		// Report provider failures as a RangeError and return only the sign of the
		// order.
		if err != nil {
			return Undefined(), vm.RangeError(err.Error())
		}
		return NumberValue(float64(cmp.Compare(order, 0))), nil
	})
}

// nfcOrder orders a and b by the UTF-16 code units of their NFC forms, returning -1, 0, or 1.
func nfcOrder(a, b string) int {
	if isASCII(a) && isASCII(b) {
		return strings.Compare(a, b)
	}
	return slices.Compare(units(normalize(a, NFC)), units(normalize(b, NFC)))
}

// collatorArgs returns the locale tags and resolved options of a localeCompare call; the options are nil when both
// locales and options are undefined.
func collatorArgs(vm *VM, args []Value) ([]string, *CollatorOptions, error) {
	// Read the locales and options arguments; with neither given there is nothing
	// to resolve.
	locales, options := arg(args, 1), arg(args, 2)
	if locales.IsUndefined() && options.IsUndefined() {
		return nil, nil, nil
	}

	// Reject null for either argument.
	if locales.Kind == KindNull || options.Kind == KindNull {
		return nil, nil, vm.TypeError(
			"String.localeCompare cannot take null locales or options; pass undefined for the defaults.")
	}

	// Decide which arguments are objects to read, and read the locale list from a
	// locales object.
	localeList := locales.Kind == KindObj && !vm.isNamespace(locales.Obj)
	optionObj := options.Kind == KindObj && !vm.isNamespace(options.Obj)
	var values []Value
	if localeList {
		read, err := readLocaleList(vm, locales)
		if err != nil {
			return nil, nil, err
		}
		values = read
	}

	// Append the option values after the tags, reading object-valued boolean
	// options as true.
	tagCount := len(values)
	if optionObj {
		for i, key := range collatorOptionKeys {
			v, err := vm.Get(options, Key(key))
			if err != nil {
				return nil, nil, err
			}
			// The boolean options take an object as true without converting it.
			if (i == optNumeric || i == optIgnorePunctuation) && v.Kind == KindObj {
				v = BoolValue(true)
			}
			values = append(values, v)
		}
	}

	// Convert every collected value to a string.
	values, err := convertAll(vm, []Hint{HintString}, values)
	if err != nil {
		return nil, nil, err
	}

	// Take the tags from the locale list or from the single locale string.
	var tags []Value
	switch {
	case localeList:
		tags = values[:tagCount]
	case locales.Kind == KindStr:
		tags = []Value{locales}
	}

	// Split out the option values and resolve them.
	opts := make([]Value, optCount)
	if optionObj {
		copy(opts, values[tagCount:])
	}
	return resolveCollator(vm, tags, opts)
}

// readLocaleList reads the elements of an array-like locale list.
func readLocaleList(vm *VM, list Value) ([]Value, error) {
	// Read the length of the list, then each index up to it, refusing lists longer
	// than the array limit.
	lenVal, err := vm.Get(list, Key("length"))
	if err != nil {
		return nil, err
	}
	n := 0.0
	if lenVal.Kind == KindNum && lenVal.Num > 0 {
		n = toInteger(lenVal.Num)
	}
	if n > float64(vm.MaxArrayLength) {
		return nil, vm.errArrayLength()
	}
	values := make([]Value, 0, int(n))
	for i := 0; i < int(n); i++ {
		v, err := vm.GetIndex(list, i)
		if err != nil {
			return nil, err
		}
		values = append(values, v)
	}
	return values, nil
}

// resolveCollator validates the locale tags and resolves the collator options.
func resolveCollator(vm *VM, tagValues, opts []Value) ([]string, *CollatorOptions, error) {
	// Check every locale tag, rejecting non-strings and malformed tags.
	rangeErr := func(msg string) error { return vm.RangeError("String.localeCompare: " + msg) }
	tags := make([]string, 0, len(tagValues))
	for _, t := range tagValues {
		if t.Kind != KindStr {
			return nil, nil, vm.TypeError("String.localeCompare: locale value must be a string or object")
		}
		if strings.Contains(t.Str, "_") || !isValidLanguageTag(t.Str) {
			return nil, nil, rangeErr("invalid language tag: " + t.Str)
		}
		tags = append(tags, t.Str)
	}

	// Define the helpers that read an option as an optional string and restrict it
	// to a set of allowed values.
	text := func(v Value) (*string, error) {
		if v.IsUndefined() {
			return nil, nil
		}
		s, err := vm.ToString(v)
		return &s, err
	}
	choose := func(i int, allowed ...string) (*string, error) {
		// Return the option text when it is allowed; otherwise report the allowed
		// values in a RangeError.
		t, err := text(opts[i])
		if err != nil || t == nil || slices.Contains(allowed, *t) {
			return t, err
		}
		quoted := make([]string, len(allowed))
		for j, a := range allowed {
			quoted[j] = fmt.Sprintf("%q", a)
		}
		said := strings.Join(quoted, " or ")
		if len(quoted) > 2 {
			said = strings.Join(quoted[:len(quoted)-1], ", ") + ", or " + quoted[len(quoted)-1]
		}
		return nil, rangeErr(fmt.Sprintf("%s must be either %s", collatorOptionKeys[i], said))
	}

	// Validate usage and localeMatcher.
	usage, err := choose(optUsage, "sort", "search")
	if err != nil {
		return nil, nil, err
	}
	if _, err := choose(optLocaleMatcher, "lookup", "best fit"); err != nil {
		return nil, nil, err
	}

	// Read the collation and require it to be well formed.
	collation, err := text(opts[optCollation])
	if err != nil {
		return nil, nil, err
	}
	if collation != nil && !isWellFormedCollation(*collation) {
		return nil, nil, rangeErr("collation is not a well-formed collation value")
	}

	// Read numeric as a boolean when it is present.
	var numeric *bool
	if !opts[optNumeric].IsUndefined() {
		b := vm.Truthy(opts[optNumeric])
		numeric = &b
	}

	// Validate caseFirst and sensitivity against their allowed values.
	caseFirst, err := choose(optCaseFirst, "upper", "lower", "false")
	if err != nil {
		return nil, nil, err
	}
	sensitivity, err := choose(optSensitivity, "base", "accent", "case", "variant")
	if err != nil {
		return nil, nil, err
	}

	// Build the resolved options, mapping the validated strings to their enum
	// values.
	resolved := &CollatorOptions{
		Collation:         collation,
		Numeric:           numeric,
		IgnorePunctuation: !opts[optIgnorePunctuation].IsUndefined() && vm.Truthy(opts[optIgnorePunctuation]),
	}
	if usage != nil && *usage == "search" {
		resolved.Usage = UsageSearch
	}
	if caseFirst != nil {
		cf := map[string]CaseFirst{"upper": CaseFirstUpper, "lower": CaseFirstLower, "false": CaseFirstFalse}[*caseFirst]
		resolved.CaseFirst = &cf
	}
	if sensitivity != nil {
		sv := map[string]Sensitivity{
			"base": SensitivityBase, "accent": SensitivityAccent, "case": SensitivityCase, "variant": SensitivityVariant,
		}[*sensitivity]
		resolved.Sensitivity = &sv
	}
	return tags, resolved, nil
}
