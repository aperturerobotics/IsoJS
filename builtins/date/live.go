package date

import (
	"errors"
	"math"
	"strconv"

	"github.com/aperturerobotics/isojs/builtins/datelocale"

	jsvm "github.com/aperturerobotics/isojs/vm"
)

// live.go installs Date and Date.prototype on the live VM (package vm),
// ported from psychoscript's builtins/date.rs. The calendar arithmetic,
// parsing and formatting above are shared with the older VM interface in
// date.go. The live VM has no clock or locale provider, so time comes from
// the host clock and zone, and the toLocale methods format through
// datelocale, psychoscript's built-in ICU provider.

// Install defines the Date constructor, Date.now, Date.parse, Date.UTC and the
// methods of Date.prototype.
func Install(v *jsvm.Vm) {
	// The constructor reads at most seven components.
	proto := v.NewObject()
	v.Realm.DateProto = proto
	ctor := v.Ctor("Date", maxDateCtorArgs, liveDateCtor, proto, jsvm.UndefValue())
	v.Method(ctor.Obj, "now", 0, liveDateNow)
	v.Method(ctor.Obj, "parse", 1, liveDateParse)
	v.Method(ctor.Obj, "UTC", maxDateCtorArgs, liveDateUTC)

	// Conversions and formatting, in psychoscript's definition order.
	for _, m := range []struct {
		name   string
		length int
		fn     jsvm.HostFn
	}{
		{"getTime", 0, liveGetTime},
		{"valueOf", 0, liveGetTime},
		{"toISOString", 0, liveToISOString},
		{"toJSON", 1, liveToJSON},
		{"toString", 0, liveFormat("toString", ISOString)},
		{"toDateString", 0, liveFormat("toDateString", func(t float64) string { return dateString(t, nil) })},
		{"toTimeString", 0, liveFormat("toTimeString", func(t float64) string { return timeString(t, nil) })},
		{"toUTCString", 0, liveFormat("toUTCString", utcString)},
		{"toGMTString", 0, liveFormat("toUTCString", utcString)},
		{"toLocaleString", 0, liveLocale("toLocaleString", datelocale.KindDateTime)},
		{"toLocaleDateString", 0, liveLocale("toLocaleDateString", datelocale.KindDate)},
		{"toLocaleTimeString", 0, liveLocale("toLocaleTimeString", datelocale.KindTime)},
	} {
		v.Method(proto, m.name, m.length, m.fn)
	}

	// Getters and setters share one function each, told apart by callee data.
	for i, name := range dateGetters {
		v.DefineHidden(proto, v.Atoms.Intern(name), v.NativeFunction(name, 0, liveGetter, jsvm.NumValue(float64(i))))
	}
	v.Method(proto, "getTimezoneOffset", 0, liveTimezoneOffset)
	for i, spec := range dateSetters {
		v.DefineHidden(proto, v.Atoms.Intern(spec.name), v.NativeFunction(spec.name, spec.length, liveSetter, jsvm.NumValue(float64(i))))
	}
}

// liveThisDate returns the Date a Date.prototype method named name was called
// on, or throws psychoscript's incompatible receiver error.
func liveThisDate(v *jsvm.Vm, this jsvm.Value, name string) (*jsvm.DateData, error) {
	if d := v.DateOf(this); d != nil {
		return d, nil
	}
	return nil, v.ThrowIncompatible("Date.prototype."+name, this)
}

// liveNumbers converts at most seven components with ToNumber, in order.
func liveNumbers(v *jsvm.Vm, args []jsvm.Value) ([]float64, error) {
	args = args[:min(len(args), maxDateCtorArgs)]
	out := make([]float64, len(args))
	for i, a := range args {
		n, err := v.ToNumber(a)
		if err != nil {
			return nil, err
		}
		out[i] = n
	}
	return out, nil
}

// liveDateCtor is Date(...), which gives the current time as text, and
// new Date(...), which reads a Date, a primitive or calendar components.
func liveDateCtor(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// Without new the result is the current time's text.
	if this.Kind != jsvm.KindUninit {
		return v.StrVal(Display(TimeClip(SystemNowMS()))), nil
	}

	// No arguments is now, one is a Date, text or a number, and more are
	// local calendar components.
	var t float64
	switch len(args) {
	case 0:
		t = TimeClip(SystemNowMS())
	case 1:
		if d := v.DateOf(args[0]); d != nil {
			t = d.Time
			break
		}
		prim, err := v.ToPrimitive(args[0], jsvm.HintDefault)
		if err != nil {
			return jsvm.UndefValue(), err
		}
		if prim.Kind == jsvm.KindStr {
			t = Parse(v.Text(prim.Str), nil)
			break
		}
		n, err := v.ToNumber(prim)
		if err != nil {
			return jsvm.UndefValue(), err
		}
		t = TimeClip(n)
	default:
		nums, err := liveNumbers(v, args)
		if err != nil {
			return jsvm.UndefValue(), err
		}
		t = TimeClip(utc(FromComponents(nums), nil))
	}
	return v.NewDate(t), nil
}

// liveDateNow is Date.now.
func liveDateNow(*jsvm.Vm, jsvm.Value, []jsvm.Value, jsvm.Id) (jsvm.Value, error) {
	return jsvm.NumValue(TimeClip(SystemNowMS())), nil
}

// liveDateParse is Date.parse(text).
func liveDateParse(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	s, err := v.ToString(jsvm.Arg(args, 0))
	if err != nil {
		return jsvm.UndefValue(), err
	}
	return jsvm.NumValue(Parse(s, nil)), nil
}

// liveDateUTC is Date.UTC(year, month, ...), the time value of UTC components.
func liveDateUTC(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	nums, err := liveNumbers(v, args)
	if err != nil {
		return jsvm.UndefValue(), err
	}
	return jsvm.NumValue(TimeClip(FromComponents(nums))), nil
}

// liveGetTime is Date.prototype.getTime and valueOf.
func liveGetTime(v *jsvm.Vm, this jsvm.Value, _ []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	d, err := liveThisDate(v, this, "getTime")
	if err != nil {
		return jsvm.UndefValue(), err
	}
	return jsvm.NumValue(d.Time), nil
}

// liveToISOString is Date.prototype.toISOString; an invalid date throws.
func liveToISOString(v *jsvm.Vm, this jsvm.Value, _ []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	d, err := liveThisDate(v, this, "toISOString")
	if err != nil {
		return jsvm.UndefValue(), err
	}
	if !isFinite(d.Time) {
		return jsvm.UndefValue(), v.ThrowRangeError("Invalid time value.")
	}
	return v.StrVal(ISOString(d.Time)), nil
}

// liveToJSON is Date.prototype.toJSON: the ISO text, or null when invalid.
func liveToJSON(v *jsvm.Vm, this jsvm.Value, _ []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	d, err := liveThisDate(v, this, "toJSON")
	if err != nil {
		return jsvm.UndefValue(), err
	}
	if !isFinite(d.Time) {
		return jsvm.NullValue(), nil
	}
	return v.StrVal(ISOString(d.Time)), nil
}

// liveFormat returns a Date.prototype method named name that formats a valid
// date with format and an invalid one as "Invalid Date".
func liveFormat(name string, format func(float64) string) jsvm.HostFn {
	return func(v *jsvm.Vm, this jsvm.Value, _ []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
		d, err := liveThisDate(v, this, name)
		if err != nil {
			return jsvm.UndefValue(), err
		}
		if !isFinite(d.Time) {
			return v.StrVal("Invalid Date"), nil
		}
		return v.StrVal(format(d.Time)), nil
	}
}

// liveLocale returns the toLocale method named name for kind. It reads the
// locales and options as psychoscript does with its built-in ICU provider:
// null for either throws, the tags and options convert to primitives before
// any is read as text, and resolution checks the time zone against the zone
// data. An invalid date resolves to no options and formats as "Invalid Date".
func liveLocale(name string, kind datelocale.DateKind) jsvm.HostFn {
	return func(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
		// The receiver must be a Date, and null locales or options throw.
		d, err := liveThisDate(v, this, name)
		if err != nil {
			return jsvm.UndefValue(), err
		}
		locales, options := liveArg(args, 0), liveArg(args, 1)
		if locales.Kind == jsvm.KindNull || options.Kind == jsvm.KindNull {
			return jsvm.UndefValue(), v.ThrowTypeError("Cannot convert undefined or null to object.")
		}

		// Read the tags and options before resolving either.
		request := &datelocale.Request{Kind: kind}
		if request.Tags, err = liveLocaleTags(v, locales); err != nil {
			return jsvm.UndefValue(), err
		}
		if err := liveDateOptions(v, options, &request.Options); err != nil {
			return jsvm.UndefValue(), err
		}

		// Resolve against the zone data, then format the resolved options.
		resolved, err := datelocale.Resolve(d.Time, request, true)
		if err != nil {
			return jsvm.UndefValue(), liveDateError(v, err)
		}
		if resolved == nil {
			return v.StrVal("Invalid Date"), nil
		}
		text, err := datelocale.Format(d.Time, request.Tags, resolved)
		if err != nil {
			return jsvm.UndefValue(), v.ThrowRangeError(err.Error())
		}
		return v.StrVal(text), nil
	}
}

// liveArg returns args[i], or undefined past the end.
func liveArg(args []jsvm.Value, i int) jsvm.Value {
	if i < len(args) {
		return args[i]
	}
	return jsvm.UndefValue()
}

// liveDateError throws a datelocale resolution error as the TypeError or
// RangeError it names.
func liveDateError(v *jsvm.Vm, err error) error {
	var de *datelocale.DateError
	if errors.As(err, &de) && de.Kind == datelocale.ErrType {
		return v.ThrowTypeError(de.Message)
	}
	if de != nil {
		return v.ThrowRangeError(de.Message)
	}
	return v.ThrowRangeError(err.Error())
}

// liveLocaleTags reads the locales argument as text tags: undefined is none,
// an array or array-like object gives its present elements, and any other
// value is one tag. Every tag converts to a primitive before any becomes text.
func liveLocaleTags(v *jsvm.Vm, locales jsvm.Value) ([]string, error) {
	// Collect the raw tag values by the argument's shape.
	var raw []jsvm.Value
	switch {
	case locales.Kind == jsvm.KindUndef:
	case locales.Kind == jsvm.KindObj:
		n, err := v.Get(locales.Obj, v.Atoms.Intern("length"))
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
		array := v.IsArray(locales)
		for i := 0; i < int(length); i++ {
			key := v.Atoms.Intern(strconv.Itoa(i))
			if !array && !v.HasProperty(locales.Obj, key) {
				continue
			}
			item, err := v.Get(locales.Obj, key)
			if err != nil {
				return nil, err
			}
			raw = append(raw, item)
		}
	default:
		raw = append(raw, locales)
	}
	for i, item := range raw {
		p, err := v.ToPrimitive(item, jsvm.HintString)
		if err != nil {
			return nil, err
		}
		raw[i] = p
	}
	tags := make([]string, len(raw))
	for i, item := range raw {
		s, err := v.ToString(item)
		if err != nil {
			return nil, err
		}
		tags[i] = s
	}
	return tags, nil
}

// maxLocaleTags bounds an array-like locales length, as psychoscript's
// largest array does.
const maxLocaleTags = 1<<32 - 1

// dateTimeOptions lists the Intl.DateTimeFormat option names in
// psychoscript's reading order. hour12 reads as a boolean and
// fractionalSecondDigits converts with the number hint; localeMatcher,
// numberingSystem and formatMatcher are read but don't shape the format.
var dateTimeOptions = []string{
	"localeMatcher", "calendar", "numberingSystem", "hour12", "hourCycle",
	"timeZone", "weekday", "era", "year", "month", "day", "dayPeriod",
	"hour", "minute", "second", "fractionalSecondDigits", "timeZoneName",
	"formatMatcher", "dateStyle", "timeStyle",
}

// liveDateOptions reads the options present on options into out. All present
// values are read, then converted to primitives, then to text or numbers.
func liveDateOptions(v *jsvm.Vm, options jsvm.Value, out *datelocale.Options) error {
	// Only an object carries options; undefined and primitives give none.
	if options.Kind != jsvm.KindObj {
		return nil
	}
	type opted struct {
		name  string
		value jsvm.Value
	}
	var present []opted
	for _, name := range dateTimeOptions {
		val, err := v.Get(options.Obj, v.Atoms.Intern(name))
		if err != nil {
			return err
		}
		if val.Kind == jsvm.KindUndef {
			continue
		}
		if name == "hour12" {
			val = jsvm.BoolValue(v.Truthy(val))
		}
		present = append(present, opted{name, val})
	}
	for i, o := range present {
		hint := jsvm.HintString
		if o.name == "fractionalSecondDigits" {
			hint = jsvm.HintNumber
		}
		p, err := v.ToPrimitive(o.value, hint)
		if err != nil {
			return err
		}
		present[i].value = p
	}
	for _, o := range present {
		if o.name == "hour12" {
			b := o.value.Kind == jsvm.KindBool && o.value.Bool
			out.Hour12 = &b
			continue
		}
		if o.name == "fractionalSecondDigits" {
			n, err := v.ToNumber(o.value)
			if err != nil {
				return err
			}
			out.FractionalSecondDigits = &n
			continue
		}
		field := dateOptionField(out, o.name)
		if field == nil {
			continue
		}
		s, err := v.ToString(o.value)
		if err != nil {
			return err
		}
		*field = &s
	}
	return nil
}

// dateOptionField returns the text field of out for the option name, or nil
// for an option that doesn't shape the format.
func dateOptionField(out *datelocale.Options, name string) **string {
	switch name {
	case "calendar":
		return &out.Calendar
	case "hourCycle":
		return &out.HourCycle
	case "timeZone":
		return &out.TimeZone
	case "weekday":
		return &out.Weekday
	case "era":
		return &out.Era
	case "year":
		return &out.Year
	case "month":
		return &out.Month
	case "day":
		return &out.Day
	case "dayPeriod":
		return &out.DayPeriod
	case "hour":
		return &out.Hour
	case "minute":
		return &out.Minute
	case "second":
		return &out.Second
	case "timeZoneName":
		return &out.TimeZoneName
	case "dateStyle":
		return &out.DateStyle
	case "timeStyle":
		return &out.TimeStyle
	}
	return nil
}

// liveTimezoneOffset is Date.prototype.getTimezoneOffset in minutes.
func liveTimezoneOffset(v *jsvm.Vm, this jsvm.Value, _ []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	d, err := liveThisDate(v, this, "getTimezoneOffset")
	if err != nil {
		return jsvm.UndefValue(), err
	}
	if !isFinite(d.Time) {
		return jsvm.NumValue(math.NaN()), nil
	}
	return jsvm.NumValue((d.Time-localTime(d.Time, nil))/msPerMinute + 0.0), nil
}

// liveGetter is the sixteen calendar field getters; callee data indexes
// dateGetters, local fields first and UTC fields after.
func liveGetter(v *jsvm.Vm, this jsvm.Value, _ []jsvm.Value, callee jsvm.Id) (jsvm.Value, error) {
	// An invalid date has no fields.
	which := int(v.CalleeData(callee).Num)
	d, err := liveThisDate(v, this, dateGetters[which])
	if err != nil {
		return jsvm.UndefValue(), err
	}
	if !isFinite(d.Time) {
		return jsvm.NumValue(math.NaN()), nil
	}

	// The first eight getters read local time.
	t := d.Time
	if which < 8 {
		t = localTime(t, nil)
	}
	f := fields(t)
	return jsvm.NumValue(float64([8]int64{f.year, f.month, f.date, f.weekday, f.hours, f.minutes, f.seconds, f.ms}[which%8])), nil
}

// liveSetter is the fifteen setters; callee data indexes dateSetters. It
// converts the arguments it reads, rebuilds the time value from the changed
// fields and stores and returns it.
func liveSetter(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, callee jsvm.Id) (jsvm.Value, error) {
	// Arguments past the setter's length are not converted.
	which := int(v.CalleeData(callee).Num)
	spec := dateSetters[which]
	d, err := liveThisDate(v, this, spec.name)
	if err != nil {
		return jsvm.UndefValue(), err
	}
	vals, err := liveNumbers(v, args[:min(len(args), spec.length)])
	if err != nil {
		return jsvm.UndefValue(), err
	}
	arg := func(i int, def float64) float64 {
		if i < len(vals) {
			return vals[i]
		}
		return def
	}

	// setTime replaces the value; the others leave an invalid date invalid,
	// except the full year setters, which start from +0.
	timeVal := d.Time
	fullYear := which >= 13
	if which == 0 {
		d.Time = TimeClip(arg(0, math.NaN()))
		return jsvm.NumValue(d.Time), nil
	}
	if !fullYear && math.IsNaN(timeVal) {
		return jsvm.NumValue(math.NaN()), nil
	}

	// Odd indices set local fields and even ones UTC fields.
	local := which%2 == 1
	t := timeVal
	switch {
	case math.IsNaN(timeVal):
		t = 0
	case local:
		t = localTime(timeVal, nil)
	}

	// Split the base time into the components the setter replaces.
	f := fields(t)
	h, m, s, ms := float64(f.hours), float64(f.minutes), float64(f.seconds), float64(f.ms)
	dn := day(t)
	y, mo, dt := float64(f.year), float64(f.month), float64(f.date)
	first := arg(0, math.NaN())
	var dateVal float64
	switch which {
	case 1, 2:
		dateVal = makeDate(dn, makeTime(h, m, s, first))
	case 3, 4:
		dateVal = makeDate(dn, makeTime(h, m, first, arg(1, ms)))
	case 5, 6:
		dateVal = makeDate(dn, makeTime(h, first, arg(1, s), arg(2, ms)))
	case 7, 8:
		dateVal = makeDate(dn, makeTime(first, arg(1, m), arg(2, s), arg(3, ms)))
	case 9, 10:
		dateVal = makeDate(makeDay(y, mo, first), timeWithinDay(t))
	case 11, 12:
		dateVal = makeDate(makeDay(y, first, arg(1, dt)), timeWithinDay(t))
	default:
		dateVal = makeDate(makeDay(first, arg(1, mo), arg(2, dt)), timeWithinDay(t))
	}

	// Local results convert back to UTC before clipping.
	if local {
		dateVal = utc(dateVal, nil)
	}
	d.Time = TimeClip(dateVal)
	return jsvm.NumValue(d.Time), nil
}
