package date

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	msPerSecond = 1_000.0
	msPerMinute = 60_000.0
	msPerHour   = 3_600_000.0
	// MSPerDay is the number of milliseconds in one ECMAScript day.
	MSPerDay = 86_400_000.0
	// MaxTimeMS is the maximum magnitude of a clipped ECMAScript time value (±8.64e15 ms).
	MaxTimeMS = 8.64e15
	// MaxOffsetMS is the maximum supported timezone offset magnitude (±18:00:00).
	MaxOffsetMS = 64_800_000.0
	// maxHostOffsetSecs clamps host timezone lookups to the ECMAScript epoch span.
	maxHostOffsetSecs = 8.64e12
	// maxCivilYearMagnitude prevents overflow in MakeDay before TimeClip.
	maxCivilYearMagnitude = 400_000.0
	// maxDateCtorArgs is the maximum number of numeric components read by Date(...) and Date.UTC(...).
	maxDateCtorArgs = 7
)

var (
	dayNames = [7]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
	months   = [12]string{
		"Jan", "Feb", "Mar", "Apr", "May", "Jun",
		"Jul", "Aug", "Sep", "Oct", "Nov", "Dec",
	}
)

// ---------- time model ----------

func isFinite(x float64) bool {
	return !math.IsNaN(x) && !math.IsInf(x, 0)
}

func remEuclidFloat(a, b float64) float64 {
	r := math.Mod(a, b)
	if r < 0 {
		r += math.Abs(b)
	}
	return r
}

func divEuclidInt64(a, b int64) int64 {
	q := a / b
	if a%b < 0 {
		if b > 0 {
			q--
		} else {
			q++
		}
	}
	return q
}

func remEuclidInt64(a, b int64) int64 {
	r := a % b
	if r < 0 {
		if b > 0 {
			r += b
		} else {
			r -= b
		}
	}
	return r
}

func day(t float64) float64 {
	return math.Floor(t / MSPerDay)
}

func timeWithinDay(t float64) float64 {
	return remEuclidFloat(t, MSPerDay)
}

// daysFromCivil returns days since the Unix epoch for a proleptic Gregorian date (month 1-12).
func daysFromCivil(y, m, d int64) int64 {
	// Count days in 400-year eras, with the year starting in March so that leap
	// days fall at its end.
	if m <= 2 {
		y--
	}
	era := divEuclidInt64(y, 400)
	yoe := y - era*400
	mp := (m + 9) % 12
	doy := (153*mp+2)/5 + d - 1
	doe := yoe*365 + yoe/4 - yoe/100 + doy
	return era*146_097 + doe - 719_468
}

// civilFromDays converts a day number since the Unix epoch into (year, month 0-11, date 1-31).
func civilFromDays(z int64) (int64, int64, int64) {
	// Split the day count into 400-year eras and the day within the era.
	z += 719_468
	era := divEuclidInt64(z, 146_097)
	doe := z - era*146_097
	yoe := (doe - doe/1460 + doe/36_524 - doe/146_096) / 365
	y := yoe + era*400
	doy := doe - (365*yoe + yoe/4 - yoe/100)
	mp := (5*doy + 2) / 153
	d := doy - (153*mp+2)/5 + 1

	// Convert the March-based month to a calendar month, and move January and
	// February to the next year.
	var m int64
	if mp < 10 {
		m = mp + 3
	} else {
		m = mp - 9
	}
	if m <= 2 {
		y++
	}
	return y, m - 1, d
}

// calendarFields holds the decomposed calendar components of a finite time value.
type calendarFields struct {
	year    int64
	month   int64
	date    int64
	hours   int64
	minutes int64
	seconds int64
	ms      int64
	weekday int64
}

// fields decomposes a finite millisecond timestamp into calendar components.
func fields(t float64) calendarFields {
	d := int64(day(t))
	year, month, date := civilFromDays(d)
	w := int64(timeWithinDay(t))
	return calendarFields{
		year:    year,
		month:   month,
		date:    date,
		hours:   w / 3_600_000,
		minutes: (w / 60_000) % 60,
		seconds: (w / 1_000) % 60,
		ms:      w % 1_000,
		weekday: remEuclidInt64(d+4, 7),
	}
}

func integer(x float64) float64 {
	return math.Trunc(x) + 0.0
}

// makeTime computes the ECMAScript MakeTime abstract operation.
func makeTime(h, m, s, ms float64) float64 {
	if !isFinite(h) || !isFinite(m) || !isFinite(s) || !isFinite(ms) {
		return math.NaN()
	}
	return integer(h)*msPerHour + integer(m)*msPerMinute + integer(s)*msPerSecond + integer(ms)
}

// makeDay computes the ECMAScript MakeDay abstract operation.
func makeDay(year, month, date float64) float64 {
	// Reject non-finite arguments, carry whole years out of the month, reject a
	// year outside the supported range, then add the days of the first day of the
	// month and the date.
	if !isFinite(year) || !isFinite(month) || !isFinite(date) {
		return math.NaN()
	}
	y, m, dt := integer(year), integer(month), integer(date)
	ym := y + math.Floor(m/12.0)
	if math.Abs(ym) > maxCivilYearMagnitude {
		return math.NaN()
	}
	mn := remEuclidFloat(m, 12.0)
	days := float64(daysFromCivil(int64(ym), int64(mn)+1, 1))
	return days + dt - 1.0
}

// makeDate computes the ECMAScript MakeDate abstract operation.
func makeDate(dayNum, timeVal float64) float64 {
	if !isFinite(dayNum) || !isFinite(timeVal) {
		return math.NaN()
	}
	tv := dayNum*MSPerDay + timeVal
	if !isFinite(tv) {
		return math.NaN()
	}
	return tv
}

// TimeClip implements the ECMAScript TimeClip abstract operation.
func TimeClip(t float64) float64 {
	if !isFinite(t) || math.Abs(t) > MaxTimeMS {
		return math.NaN()
	}
	return integer(t)
}

// ---------- local time ----------

// SystemUTCOffsetMS returns the host time zone's offset from UTC in milliseconds
// at UTC timestamp t along with its zone designation.
func SystemUTCOffsetMS(t float64) (float64, string) {
	// Clamp the timestamp to the host offset range, then look up the host zone
	// offset and name, using UTC when the host gives no name.
	secsFloat := math.Floor(t / msPerSecond)
	if secsFloat < -maxHostOffsetSecs {
		secsFloat = -maxHostOffsetSecs
	} else if secsFloat > maxHostOffsetSecs {
		secsFloat = maxHostOffsetSecs
	}
	name, offsetSecs := time.Unix(int64(secsFloat), 0).In(time.Local).Zone()
	if name == "" {
		name = "UTC"
	}
	return float64(offsetSecs) * msPerSecond, name
}

// SystemNowMS returns the host clock in milliseconds since the Unix epoch.
func SystemNowMS() float64 {
	return float64(time.Now().UnixMilli())
}

// NowMS returns the VM's clock timestamp if a ClockProvider is installed, else the host clock.
func NowMS(vm VM) (float64, error) {
	if clock := vm.Clock(); clock != nil {
		ms, err := clock.NowMS()
		if err != nil {
			return 0, vm.Error(err.Error())
		}
		return ms, nil
	}
	return SystemNowMS(), nil
}

// ClockUTCOffsetMS returns a sanitized UTC offset in milliseconds from a ClockProvider.
// Non-finite offsets fall back to UTC (0, "UTC") and finite offsets are clamped to ±MaxOffsetMS.
func ClockUTCOffsetMS(t float64, clock ClockProvider) (float64, string) {
	offset, designation := clock.UTCOffsetMS(t)
	if !isFinite(offset) {
		return 0, "UTC"
	}
	if offset < -MaxOffsetMS {
		offset = -MaxOffsetMS
	} else if offset > MaxOffsetMS {
		offset = MaxOffsetMS
	}
	return offset, designation
}

func offsetAt(t float64, clock ClockProvider) (float64, string) {
	if clock != nil {
		return ClockUTCOffsetMS(t, clock)
	}
	return SystemUTCOffsetMS(t)
}

func localTime(t float64, clock ClockProvider) float64 {
	if !isFinite(t) {
		return math.NaN()
	}
	offset, _ := offsetAt(t, clock)
	return t + offset
}

// utc converts a local time value back to UTC using a two-step offset lookup.
func utc(t float64, clock ClockProvider) float64 {
	// Reject a non-finite time, then subtract the offset found at the time, and
	// again at the corrected guess.
	if !isFinite(t) {
		return math.NaN()
	}
	off1, _ := offsetAt(t, clock)
	guess := t - off1
	off2, _ := offsetAt(guess, clock)
	return t - off2
}

// ---------- formatting ----------

func yearText(y int64) string {
	if y < 0 {
		return fmt.Sprintf("-%04d", -y)
	}
	return fmt.Sprintf("%04d", y)
}

// ISOString formats a finite timestamp as an ECMAScript ISO-8601 UTC string.
func ISOString(t float64) string {
	f := fields(t)
	var year string
	switch {
	case f.year >= 0 && f.year <= 9999:
		year = fmt.Sprintf("%04d", f.year)
	case f.year < 0:
		year = fmt.Sprintf("-%06d", -f.year)
	default:
		year = fmt.Sprintf("+%06d", f.year)
	}
	return fmt.Sprintf(
		"%s-%02d-%02dT%02d:%02d:%02d.%03dZ",
		year, f.month+1, f.date, f.hours, f.minutes, f.seconds, f.ms,
	)
}

// Display returns the deterministic string form of a Date time value: ISO-8601 in UTC, or "Invalid Date".
func Display(t float64) string {
	if isFinite(t) {
		return ISOString(t)
	}
	return "Invalid Date"
}

// utcString formats a finite timestamp in RFC 2822 / Date.prototype.toUTCString format.
func utcString(t float64) string {
	f := fields(t)
	return fmt.Sprintf(
		"%s, %02d %s %s %02d:%02d:%02d GMT",
		dayNames[f.weekday], f.date, months[f.month], yearText(f.year),
		f.hours, f.minutes, f.seconds,
	)
}

// dateString formats the local calendar date for Date.prototype.toDateString.
func dateString(t float64, clock ClockProvider) string {
	f := fields(localTime(t, clock))
	return fmt.Sprintf("%s %s %02d %s", dayNames[f.weekday], months[f.month], f.date, yearText(f.year))
}

func zoneName(designation string, offset float64) string {
	switch designation {
	case "UTC", "UCT", "Zulu", "Z":
		return "Coordinated Universal Time"
	case "GMT":
		if offset == 0 {
			return "Greenwich Mean Time"
		}
		return designation
	default:
		return designation
	}
}

// timeString formats the local time-of-day and zone offset for Date.prototype.toTimeString.
func timeString(t float64, clock ClockProvider) string {
	// Format the local time and the offset as GMT+hhmm, with the zone name.
	offset, designation := offsetAt(t, clock)
	f := fields(t + offset)
	mins := int64(offset / msPerMinute)
	sign := '+'
	absMins := mins
	if mins < 0 {
		sign = '-'
		absMins = -mins
	}
	return fmt.Sprintf(
		"%02d:%02d:%02d GMT%c%02d%02d (%s)",
		f.hours, f.minutes, f.seconds, sign, absMins/60, absMins%60, zoneName(designation, offset),
	)
}

// LocaleFallback formats a timestamp without locale data using UTC ISO-8601 (or its date/time part).
func LocaleFallback(t float64, kind DateKind) string {
	if !isFinite(t) {
		return "Invalid Date"
	}
	iso := ISOString(t)
	datePart, timePart, _ := strings.Cut(iso, "T")
	switch kind {
	case DateKindDate:
		return datePart
	case DateKindTime:
		return timePart
	default:
		return iso
	}
}

// ---------- built-ins ----------

// DateTimeOptions lists the Intl.DateTimeFormat option names in ECMAScript read order.
var DateTimeOptions = []string{
	"localeMatcher",
	"calendar",
	"numberingSystem",
	"hour12",
	"hourCycle",
	"timeZone",
	"weekday",
	"era",
	"year",
	"month",
	"day",
	"dayPeriod",
	"hour",
	"minute",
	"second",
	"fractionalSecondDigits",
	"timeZoneName",
	"formatMatcher",
	"dateStyle",
	"timeStyle",
}

const (
	optHour12Idx                 = 3
	optFractionalSecondDigitsIdx = 15
)

var dateGetters = [16]string{
	"getFullYear",
	"getMonth",
	"getDate",
	"getDay",
	"getHours",
	"getMinutes",
	"getSeconds",
	"getMilliseconds",
	"getUTCFullYear",
	"getUTCMonth",
	"getUTCDate",
	"getUTCDay",
	"getUTCHours",
	"getUTCMinutes",
	"getUTCSeconds",
	"getUTCMilliseconds",
}

type setterSpec struct {
	name   string
	length int
}

var dateSetters = [15]setterSpec{
	{"setTime", 1},
	{"setMilliseconds", 1},
	{"setUTCMilliseconds", 1},
	{"setSeconds", 2},
	{"setUTCSeconds", 2},
	{"setMinutes", 3},
	{"setUTCMinutes", 3},
	{"setHours", 4},
	{"setUTCHours", 4},
	{"setDate", 1},
	{"setUTCDate", 1},
	{"setMonth", 2},
	{"setUTCMonth", 2},
	{"setFullYear", 3},
	{"setUTCFullYear", 3},
}

// Setup installs the Date constructor and Date.prototype methods on vm.
func Setup(vm VM) {
	// Create the Date prototype and constructor, with the static methods and the
	// shared prototype methods.
	proto := vm.NewPlainObject(vm.ObjectProto())
	vm.SetDateProto(proto)
	ctor := vm.NewCtor("Date", maxDateCtorArgs, dateCtor, proto, UndefValue())
	vm.DefineMethods(ctor, []MethodSpec{
		{Name: "now", Length: 0, Fn: dateNow},
		{Name: "parse", Length: 1, Fn: dateParse},
		{Name: "UTC", Length: maxDateCtorArgs, Fn: dateUTC},
	})
	vm.DefineMethods(proto, []MethodSpec{
		{Name: "getTime", Length: 0, Fn: getTime},
		{Name: "valueOf", Length: 0, Fn: getTime},
		{Name: "toISOString", Length: 0, Fn: toISOString},
		{Name: "toJSON", Length: 1, Fn: toJSON},
		{Name: "toString", Length: 0, Fn: toString},
		{Name: "toDateString", Length: 0, Fn: toDateString},
		{Name: "toTimeString", Length: 0, Fn: toTimeString},
		{Name: "toUTCString", Length: 0, Fn: toUTCString},
		{Name: "toGMTString", Length: 0, Fn: toUTCString},
		{Name: "toLocaleString", Length: 0, Fn: toLocaleString},
		{Name: "toLocaleDateString", Length: 0, Fn: toLocaleDateString},
		{Name: "toLocaleTimeString", Length: 0, Fn: toLocaleTimeString},
	})
	for i, name := range dateGetters {
		fn := vm.NewNativeFn(name, 0, dateGetter, NumValue(float64(i)))
		vm.DefineHidden(proto, name, fn)
	}
	vm.DefineMethod(proto, "getTimezoneOffset", 0, getTimezoneOffset)
	for i, spec := range dateSetters {
		fn := vm.NewNativeFn(spec.name, spec.length, dateSetter, NumValue(float64(i)))
		vm.DefineHidden(proto, spec.name, fn)
	}
}

// NewDate allocates a new Date object on vm with internal time value t.
func NewDate(vm VM, t float64) Value {
	vm.EnsureDate()
	return ObjValue(vm.AllocDate(vm.DateProto(), t))
}

// TimeOf returns the internal time value if v is a Date object.
func TimeOf(vm VM, v Value) (float64, bool) {
	if v.Kind != KindObj {
		return 0, false
	}
	return vm.DateTime(v.Obj)
}

func thisDate(vm VM, this Value, name string) (ObjID, float64, error) {
	if this.Kind == KindObj {
		if t, ok := vm.DateTime(this.Obj); ok {
			return this.Obj, t, nil
		}
	}
	return 0, 0, vm.IncompatibleReceiver("Date.prototype."+name, this)
}

func argAt(args []Value, idx int) Value {
	if idx < len(args) {
		return args[idx]
	}
	return UndefValue()
}

// convertNumbers converts up to 7 component arguments to float64 via Number hint.
func convertNumbers(vm VM, args []Value) ([]float64, error) {
	// Take at most seven arguments, convert them with the Number hint, and read
	// each as a number.
	n := len(args)
	if n > maxDateCtorArgs {
		n = maxDateCtorArgs
	}
	vals := make([]Value, n)
	copy(vals, args[:n])
	if err := vm.Convert([]Hint{HintNumber}, vals, true); err != nil {
		return nil, err
	}
	out := make([]float64, n)
	for i, v := range vals {
		num, err := vm.NumberOf(v)
		if err != nil {
			return nil, err
		}
		out[i] = num
	}
	return out, nil
}

// FromComponents combines up to 7 calendar components (year, month, date, hours,
// minutes, seconds, ms) as new Date(...) and Date.UTC(...) do, mapping years 0..99 to 1900..1999.
func FromComponents(nums []float64) float64 {
	// Read each component, with a default when absent, and map two-digit years to
	// the 1900s, then build the date.
	get := func(i int, def float64) float64 {
		if i < len(nums) {
			return nums[i]
		}
		return def
	}
	y := get(0, math.NaN())
	if !math.IsNaN(y) {
		yi := integer(y)
		if yi >= 0 && yi <= 99 {
			y = 1900.0 + yi
		}
	}
	dayn := makeDay(y, get(1, 0), get(2, 1))
	return makeDate(dayn, makeTime(get(3, 0), get(4, 0), get(5, 0), get(6, 0)))
}

// dateCtor implements both Date() (returning a string) and new Date(...).
func dateCtor(vm VM, this Value, args []Value, _ ObjID) (Value, error) {
	if this.Kind != KindUninit {
		now, err := NowMS(vm)
		if err != nil {
			return UndefValue(), err
		}
		return vm.StringVal(Display(TimeClip(now))), nil
	}

	var t float64
	switch len(args) {
	case 0:
		now, err := NowMS(vm)
		if err != nil {
			return vm.FinishConversion(UndefValue(), err)
		}
		t = TimeClip(now)
	case 1:
		if dt, ok := TimeOf(vm, args[0]); ok {
			t = dt
		} else {
			p := []Value{args[0]}
			if err := vm.Convert([]Hint{HintDefault}, p, false); err != nil {
				return vm.FinishConversion(UndefValue(), err)
			}
			if p[0].Kind == KindStr {
				t = Parse(p[0].Str, vm.Clock())
			} else {
				num, err := vm.NumberOf(p[0])
				if err != nil {
					return vm.FinishConversion(UndefValue(), err)
				}
				t = TimeClip(num)
			}
		}
	default:
		nums, err := convertNumbers(vm, args)
		if err != nil {
			return vm.FinishConversion(UndefValue(), err)
		}
		t = TimeClip(utc(FromComponents(nums), vm.Clock()))
	}
	return vm.FinishConversion(NewDate(vm, t), nil)
}

func dateNow(vm VM, _ Value, _ []Value, _ ObjID) (Value, error) {
	now, err := NowMS(vm)
	if err != nil {
		return UndefValue(), err
	}
	return NumValue(TimeClip(now)), nil
}

func dateParse(vm VM, _ Value, args []Value, _ ObjID) (Value, error) {
	s, err := vm.StringOf(argAt(args, 0))
	if err != nil {
		return UndefValue(), err
	}
	return NumValue(Parse(s, vm.Clock())), nil
}

func dateUTC(vm VM, _ Value, args []Value, _ ObjID) (Value, error) {
	nums, err := convertNumbers(vm, args)
	if err != nil {
		return vm.FinishConversion(UndefValue(), err)
	}
	return vm.FinishConversion(NumValue(TimeClip(FromComponents(nums))), nil)
}

func getTime(vm VM, this Value, _ []Value, _ ObjID) (Value, error) {
	_, t, err := thisDate(vm, this, "getTime")
	if err != nil {
		return UndefValue(), err
	}
	return NumValue(t), nil
}

func toISOString(vm VM, this Value, _ []Value, _ ObjID) (Value, error) {
	_, t, err := thisDate(vm, this, "toISOString")
	if err != nil {
		return UndefValue(), err
	}
	if !isFinite(t) {
		return UndefValue(), vm.RangeError("Invalid time value.")
	}
	return vm.StringVal(ISOString(t)), nil
}

func toJSON(vm VM, this Value, _ []Value, _ ObjID) (Value, error) {
	_, t, err := thisDate(vm, this, "toJSON")
	if err != nil {
		return UndefValue(), err
	}
	if !isFinite(t) {
		return NullValue(), nil
	}
	return vm.StringVal(ISOString(t)), nil
}

// formatWith checks the Date receiver and formats finite timestamps with fn.
func formatWith(vm VM, this Value, name string, fn func(float64) string) (Value, error) {
	_, t, err := thisDate(vm, this, name)
	if err != nil {
		return UndefValue(), err
	}
	if isFinite(t) {
		return vm.StringVal(fn(t)), nil
	}
	return vm.StringVal("Invalid Date"), nil
}

// formatWithClock checks the Date receiver and formats finite timestamps with a clock-aware fn.
func formatWithClock(vm VM, this Value, name string, fn func(float64, ClockProvider) string) (Value, error) {
	_, t, err := thisDate(vm, this, name)
	if err != nil {
		return UndefValue(), err
	}
	if isFinite(t) {
		return vm.StringVal(fn(t, vm.Clock())), nil
	}
	return vm.StringVal("Invalid Date"), nil
}

func toString(vm VM, this Value, _ []Value, _ ObjID) (Value, error) {
	return formatWith(vm, this, "toString", ISOString)
}

func toDateString(vm VM, this Value, _ []Value, _ ObjID) (Value, error) {
	return formatWithClock(vm, this, "toDateString", dateString)
}

func toTimeString(vm VM, this Value, _ []Value, _ ObjID) (Value, error) {
	return formatWithClock(vm, this, "toTimeString", timeString)
}

func toUTCString(vm VM, this Value, _ []Value, _ ObjID) (Value, error) {
	return formatWith(vm, this, "toUTCString", utcString)
}

// ReadLocaleArgs reads locale tags and options from JS arguments in the order of names.
// booleanIdx (if >= 0) names the option read via ToBoolean; numeric selects options converted with HintNumber.
func ReadLocaleArgs(
	vm VM,
	locales, options Value,
	names []string,
	booleanIdx int,
	numeric func(int) bool,
) (LocaleArgs, error) {
	// Declare the tags and the options read.
	var tags []Value
	var opted []OptionEntry

	// Read locale list and options inside vm.Reading so getter side effects are ordered.
	err := vm.Reading(func() error {
		switch locales.Kind {
		case KindUndef:
			// No locale tags provided.
		case KindObj:
			if items, ok := vm.ArrayItems(locales.Obj); ok {
				tags = append(tags, items...)
			} else {
				lenVal := vm.GetProp(locales.Obj, "length")
				var length float64
				if lenVal.Kind == KindNum {
					if isFinite(lenVal.Num) && lenVal.Num > 0 {
						length = math.Trunc(lenVal.Num)
					} else if math.IsInf(lenVal.Num, 1) {
						length = lenVal.Num
					}
				}
				if length > MaxArrayLen {
					return vm.RangeError("Invalid array length")
				}
				for i := 0; i < int(length); i++ {
					key := strconv.Itoa(i)
					if vm.HasProp(locales.Obj, key) {
						tags = append(tags, vm.GetProp(locales.Obj, key))
					}
				}
			}
		default:
			tags = append(tags, locales)
		}

		if options.Kind == KindObj {
			for at, name := range names {
				val := vm.GetProp(options.Obj, name)
				if val.Kind == KindUndef {
					continue
				}
				if at == booleanIdx {
					val = BoolValue(vm.Truthy(val))
				}
				opted = append(opted, OptionEntry{Index: at, Value: val})
			}
		}
		return nil
	})
	if err != nil {
		return LocaleArgs{}, err
	}

	// Convert all locale tags and option values in a single conversion batch.
	n := len(tags)
	values := make([]Value, 0, n+len(opted))
	hints := make([]Hint, 0, n+len(opted))
	values = append(values, tags...)
	for i := 0; i < n; i++ {
		hints = append(hints, HintString)
	}
	for _, entry := range opted {
		values = append(values, entry.Value)
		if numeric != nil && numeric(entry.Index) {
			hints = append(hints, HintNumber)
		} else {
			hints = append(hints, HintString)
		}
	}
	if err := vm.Convert(hints, values, false); err != nil {
		return LocaleArgs{}, err
	}

	// Convert each tag to text, and pair each converted option with its index.
	texts := make([]string, n)
	for i := 0; i < n; i++ {
		s, err := vm.StringOf(values[i])
		if err != nil {
			return LocaleArgs{}, err
		}
		texts[i] = s
	}
	outOpts := make([]OptionEntry, len(opted))
	for i, entry := range opted {
		outOpts[i] = OptionEntry{Index: entry.Index, Value: values[n+i]}
	}
	return LocaleArgs{Tags: texts, Options: outOpts}, nil
}

// toLocale implements Date.prototype.toLocale{,Date,Time}String.
func toLocale(vm VM, this Value, args []Value, kind DateKind, name string) (Value, error) {
	// Require a Date receiver, and format with the fallback when there is no
	// locale provider.
	_, t, err := thisDate(vm, this, name)
	if err != nil {
		return UndefValue(), err
	}
	provider := vm.Locale()
	if provider == nil {
		return vm.StringVal(LocaleFallback(t, kind)), nil
	}

	// Reject null locales or options, then read and format.
	locales := argAt(args, 0)
	options := argAt(args, 1)
	if locales.Kind == KindNull || options.Kind == KindNull {
		return UndefValue(), vm.TypeError("Cannot convert undefined or null to object.")
	}
	val, err := localeRead(vm, provider, kind, t, locales, options)
	return vm.FinishConversion(val, err)
}

func toLocaleString(vm VM, this Value, args []Value, _ ObjID) (Value, error) {
	return toLocale(vm, this, args, DateKindDateTime, "toLocaleString")
}

func toLocaleDateString(vm VM, this Value, args []Value, _ ObjID) (Value, error) {
	return toLocale(vm, this, args, DateKindDate, "toLocaleDateString")
}

func toLocaleTimeString(vm VM, this Value, args []Value, _ ObjID) (Value, error) {
	return toLocale(vm, this, args, DateKindTime, "toLocaleTimeString")
}

// localeRead reads DateTimeFormat options, resolves them, and formats t through provider.
func localeRead(vm VM, provider LocaleProvider, kind DateKind, t float64, locales, options Value) (Value, error) {
	// Read the locale tags and options, converting fractionalSecondDigits with the
	// Number hint.
	parsed, err := ReadLocaleArgs(vm, locales, options, DateTimeOptions, optHour12Idx, func(at int) bool {
		return at == optFractionalSecondDigitsIdx
	})
	if err != nil {
		return UndefValue(), err
	}

	// Start with empty resolved options.
	var resolved DateLocaleOptions

	// Map string-valued DateTimeOptions indices directly to their target fields.
	strTargets := [20]**string{
		1:  &resolved.Calendar,
		4:  &resolved.HourCycle,
		5:  &resolved.TimeZone,
		6:  &resolved.Weekday,
		7:  &resolved.Era,
		8:  &resolved.Year,
		9:  &resolved.Month,
		10: &resolved.Day,
		11: &resolved.DayPeriod,
		12: &resolved.Hour,
		13: &resolved.Minute,
		14: &resolved.Second,
		16: &resolved.TimeZoneName,
		18: &resolved.DateStyle,
		19: &resolved.TimeStyle,
	}
	for _, entry := range parsed.Options {
		switch {
		case entry.Index == optHour12Idx:
			if entry.Value.Kind == KindBool {
				b := entry.Value.Bool
				resolved.Hour12 = &b
			}
		case entry.Index == optFractionalSecondDigitsIdx:
			n, err := vm.NumberOf(entry.Value)
			if err != nil {
				return UndefValue(), err
			}
			resolved.FractionalSecondDigits = &n
		case entry.Index >= 0 && entry.Index < len(strTargets) && strTargets[entry.Index] != nil:
			s, err := vm.StringOf(entry.Value)
			if err != nil {
				return UndefValue(), err
			}
			*strTargets[entry.Index] = &s
		}
	}

	// Resolve the request, mapping a LocaleError to the matching JS error, then
	// format with the provider.
	req := &DateLocaleRequest{
		Kind:    kind,
		Tags:    parsed.Tags,
		Options: resolved,
	}
	opts, valid, err := vm.ResolveDateLocale(t, req, !vm.HasCustomLocale())
	if err != nil {
		var le *LocaleError
		if errors.As(err, &le) {
			if le.Kind == LocaleTypeError {
				return UndefValue(), vm.TypeError(le.Message)
			}
			return UndefValue(), vm.RangeError(le.Message)
		}
		return UndefValue(), err
	}
	if !valid {
		return vm.StringVal("Invalid Date"), nil
	}
	formatted, err := provider.FormatDate(t, req.Tags, opts)
	if err != nil {
		return UndefValue(), vm.RangeError(err.Error())
	}
	return vm.StringVal(formatted), nil
}

// getTimezoneOffset implements Date.prototype.getTimezoneOffset.
func getTimezoneOffset(vm VM, this Value, _ []Value, _ ObjID) (Value, error) {
	_, t, err := thisDate(vm, this, "getTimezoneOffset")
	if err != nil {
		return UndefValue(), err
	}
	if !isFinite(t) {
		return NumValue(math.NaN()), nil
	}
	return NumValue((t-localTime(t, vm.Clock()))/msPerMinute + 0.0), nil
}

// dateGetter dispatches all 16 local and UTC calendar field getters.
func dateGetter(vm VM, this Value, _ []Value, callee ObjID) (Value, error) {
	// Find which getter was called, and require a Date receiver.
	which := 0
	if data := vm.NativeData(callee); data.Kind == KindNum {
		which = int(data.Num)
	}
	_, t, err := thisDate(vm, this, dateGetters[which])
	if err != nil {
		return UndefValue(), err
	}

	// Return NaN for an invalid time, and convert to local time for a local
	// getter.
	if !isFinite(t) {
		return NumValue(math.NaN()), nil
	}
	if which < 8 {
		t = localTime(t, vm.Clock())
	}

	// Pick the field out of the calendar fields.
	f := fields(t)
	var val int64
	switch which % 8 {
	case 0:
		val = f.year
	case 1:
		val = f.month
	case 2:
		val = f.date
	case 3:
		val = f.weekday
	case 4:
		val = f.hours
	case 5:
		val = f.minutes
	case 6:
		val = f.seconds
	default:
		val = f.ms
	}
	return NumValue(float64(val)), nil
}

// dateSetter wraps setDateField with FinishConversion cleanup.
func dateSetter(vm VM, this Value, args []Value, callee ObjID) (Value, error) {
	val, err := setDateField(vm, this, args, callee)
	return vm.FinishConversion(val, err)
}

// setDateField converts setter arguments and updates the Date object's internal time value.
func setDateField(vm VM, this Value, args []Value, callee ObjID) (Value, error) {
	// Find which setter was called and require a Date receiver.
	which := 0
	if data := vm.NativeData(callee); data.Kind == KindNum {
		which = int(data.Num)
	}
	spec := dateSetters[which]
	id, timeVal, err := thisDate(vm, this, spec.name)
	if err != nil {
		return UndefValue(), err
	}

	// Take at most the arguments the setter accepts, and convert them with the
	// time value, using the Number hint.
	givenLen := len(args)
	if givenLen > spec.length {
		givenLen = spec.length
	}
	listed := make([]Value, 0, givenLen+1)
	listed = append(listed, NumValue(timeVal))
	listed = append(listed, args[:givenLen]...)
	if err := vm.Convert([]Hint{HintNumber}, listed, true); err != nil {
		return UndefValue(), err
	}

	// Read the time value and the arguments as numbers.
	timeVal = listed[0].Num
	vals := make([]float64, givenLen)
	for i := 0; i < givenLen; i++ {
		num, err := vm.NumberOf(listed[i+1])
		if err != nil {
			return UndefValue(), err
		}
		vals[i] = num
	}

	// Return NaN when the time is invalid, except for setTime and the setFullYear
	// setters.
	fullYear := which >= 13
	if which != 0 && !fullYear && math.IsNaN(timeVal) {
		return NumValue(math.NaN()), nil
	}

	// Define a helper that returns an argument or its default.
	argOr := func(i int, def float64) float64 {
		if i < len(vals) {
			return vals[i]
		}
		return def
	}

	// Compute the updated time value. setTime clips its argument; any other setter
	// replaces the fields it sets, in local time or in UTC.
	var updated float64
	if which == 0 {
		updated = TimeClip(argOr(0, math.NaN()))
	} else {
		local := which%2 == 1
		var t float64
		switch {
		case math.IsNaN(timeVal):
			t = 0
		case local:
			t = localTime(timeVal, vm.Clock())
		default:
			t = timeVal
		}
		f := fields(t)
		h, m, s, ms := float64(f.hours), float64(f.minutes), float64(f.seconds), float64(f.ms)
		d := day(t)
		y, mo, dt := float64(f.year), float64(f.month), float64(f.date)
		first := argOr(0, math.NaN())

		var dateVal float64
		switch which {
		case 1, 2:
			dateVal = makeDate(d, makeTime(h, m, s, first))
		case 3, 4:
			dateVal = makeDate(d, makeTime(h, m, first, argOr(1, ms)))
		case 5, 6:
			dateVal = makeDate(d, makeTime(h, first, argOr(1, s), argOr(2, ms)))
		case 7, 8:
			dateVal = makeDate(d, makeTime(first, argOr(1, m), argOr(2, s), argOr(3, ms)))
		case 9, 10:
			dateVal = makeDate(makeDay(y, mo, first), timeWithinDay(t))
		case 11, 12:
			dateVal = makeDate(makeDay(y, first, argOr(1, dt)), timeWithinDay(t))
		default:
			dateVal = makeDate(makeDay(first, argOr(1, mo), argOr(2, dt)), timeWithinDay(t))
		}
		if local {
			updated = TimeClip(utc(dateVal, vm.Clock()))
		} else {
			updated = TimeClip(dateVal)
		}
	}
	vm.SetDateTime(id, updated)
	return NumValue(updated), nil
}
