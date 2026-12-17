package date

import (
	"errors"
	"math"
	"strconv"

	jsvm "github.com/aperturerobotics/isojs/vm"
)

// live_number.go reads toLocale*String arguments on the live VM and formats
// Number.prototype.toLocaleString and BigInt.prototype.toLocaleString,
// ported from psychoscript's read_locale_args (builtins/date.rs) and
// number_locale::to_locale_string.

// LiveNumberToLocaleString formats input for a toLocaleString call's
// locales and options. method names the caller in error messages, as
// "Number.prototype.toLocaleString". Null locales or options throw a
// TypeError. The tags and Intl.NumberFormat options are read and converted
// as liveLocaleArgs does, resolved in Intl.NumberFormat order, and
// formatted with the built-in CLDR symbols.
func LiveNumberToLocaleString(v *jsvm.Vm, input Numeric, args []jsvm.Value, method string) (string, error) {
	// Null locales or options throw before anything is read.
	locales, options := liveArg(args, 0), liveArg(args, 1)
	if locales.Kind == jsvm.KindNull || options.Kind == jsvm.KindNull {
		return "", v.ThrowTypeError("Cannot convert undefined or null to object.")
	}
	tags, opts, err := liveLocaleArgs(v, locales, options, NumberOptionsNames, -1, IsNumericOption)
	if err != nil {
		return "", err
	}

	// Each present option becomes a Prim at its NumberOptionsNames index.
	req := NumberLocaleRequest{Method: method, Tags: tags, Options: make([]*Prim, len(NumberOptionsNames))}
	for i, p := range opts {
		if req.Options[i], err = livePrim(v, p); err != nil {
			return "", err
		}
	}
	if _, lerr := localeOf(req.Tags); lerr != nil {
		return "", liveLocaleError(v, lerr)
	}
	resolved, lerr := ResolveNumberOptions(&req)
	if lerr != nil {
		return "", liveLocaleError(v, lerr)
	}
	out, err := FormatNumber(input, req.Tags, &resolved)
	if err != nil {
		var le *LocaleError
		if errors.As(err, &le) {
			return "", liveLocaleError(v, le)
		}
		return "", v.ThrowRangeError(err.Error())
	}
	return out, nil
}

// livePrim converts an option value into a Prim, or nil for an absent one.
// An object the conversion left as it was, such as a function, is held as
// its string form, as psychoscript's opaque value is (number_locale.rs 709).
func livePrim(v *jsvm.Vm, p jsvm.Value) (*Prim, error) {
	switch p.Kind {
	case jsvm.KindNull:
		return &Prim{Kind: PrimNull}, nil
	case jsvm.KindBool:
		return &Prim{Kind: PrimBool, Bool: p.Bool}, nil
	case jsvm.KindNum:
		return &Prim{Kind: PrimNum, Num: p.Num}, nil
	case jsvm.KindStr:
		s, _ := v.ToString(p)
		return &Prim{Kind: PrimStr, Str: s}, nil
	case jsvm.KindBig:
		return &Prim{Kind: PrimBig, Str: v.BigOf(p).String()}, nil
	case jsvm.KindSym:
		return &Prim{Kind: PrimSym}, nil
	case jsvm.KindObj:
		s, err := v.ToString(p)
		return &Prim{Kind: PrimObj, Str: s}, err
	default:
		return nil, nil
	}
}

// liveLocaleError throws a LocaleError as the TypeError or RangeError it
// names.
func liveLocaleError(v *jsvm.Vm, err *LocaleError) error {
	if err.Kind == LocaleTypeError {
		return v.ThrowTypeError(err.Message)
	}
	return v.ThrowRangeError(err.Message)
}

// liveLocaleArgs reads a toLocale*String call's arguments as psychoscript's
// read_locale_args does. First the raw tags: a real array's items, an
// array-like object's present elements, or the one value. Then, in names
// order, each option the options object has, through its getters; the
// option at index boolean reads as Boolean(value). Only after every read do
// the tags and then the options convert to primitives, numeric options with
// the number hint, and the tags then become text. opts[i] is names[i]'s
// primitive, undefined when absent.
func liveLocaleArgs(
	v *jsvm.Vm,
	locales, options jsvm.Value,
	names []string,
	boolean int,
	numeric func(int) bool,
) (tags []string, opts []jsvm.Value, err error) {
	// Collect the raw tags before reading any option.
	raw, err := liveRawTags(v, locales)
	if err != nil {
		return nil, nil, err
	}

	// Read every present option before converting any value.
	opts = make([]jsvm.Value, len(names))
	var present []int
	if options.Kind == jsvm.KindObj {
		for i, name := range names {
			val, err := v.Get(options.Obj(), v.Atoms.Intern(name))
			if err != nil {
				return nil, nil, err
			}
			if val.Kind == jsvm.KindUndef {
				continue
			}
			if i == boolean {
				val = jsvm.BoolValue(v.Truthy(val))
			}
			opts[i] = val
			present = append(present, i)
		}
	}

	// Convert the tags, then the options, to primitives in one pass.
	for i, item := range raw {
		if raw[i], err = v.ToPrimitive(item, jsvm.HintString); err != nil {
			return nil, nil, err
		}
	}
	for _, i := range present {
		hint := jsvm.HintString
		if numeric(i) {
			hint = jsvm.HintNumber
		}
		if opts[i], err = v.ToPrimitive(opts[i], hint); err != nil {
			return nil, nil, err
		}
	}
	tags = make([]string, len(raw))
	for i, item := range raw {
		if tags[i], err = v.ToString(item); err != nil {
			return nil, nil, err
		}
	}
	return tags, opts, nil
}

// liveRawTags collects the locales argument's tag values unconverted:
// undefined is none, an array or array-like object gives its present
// elements, and any other value is one tag.
func liveRawTags(v *jsvm.Vm, locales jsvm.Value) ([]jsvm.Value, error) {
	// Only an object is a list of tags.
	switch locales.Kind {
	case jsvm.KindUndef:
		return nil, nil
	case jsvm.KindObj:
	default:
		return []jsvm.Value{locales}, nil
	}

	// Read the array-like length, bounded as psychoscript's largest array.
	n, err := v.Get(locales.Obj(), v.Atoms.Intern("length"))
	if err != nil {
		return nil, err
	}
	length := 0.0
	if n.Kind == jsvm.KindNum && n.Num > 0 && !math.IsNaN(n.Num) {
		length = math.Trunc(n.Num)
	}
	if length > maxLocaleTags {
		return nil, v.ThrowRangeError("Invalid array length")
	}

	// A real array gives every index; an array-like only present ones.
	array := v.IsArray(locales)
	var raw []jsvm.Value
	for i := 0; i < int(length); i++ {
		key := v.Atoms.Intern(strconv.Itoa(i))
		if !array && !v.HasProperty(locales.Obj(), key) {
			continue
		}
		item, err := v.Get(locales.Obj(), key)
		if err != nil {
			return nil, err
		}
		raw = append(raw, item)
	}
	return raw, nil
}
