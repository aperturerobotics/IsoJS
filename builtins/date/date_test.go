package date

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

// ---------- test VM ----------

// testError is a JavaScript error raised by testVM, tagged with its constructor name.
type testError struct {
	name    string
	message string
}

func (e *testError) Error() string { return e.name + ": " + e.message }

// testObj is a heap object in testVM.
type testObj struct {
	proto    ObjID
	props    map[string]Value
	getters  map[string]func() Value
	isDate   bool
	time     float64
	isArray  bool
	items    []Value
	fn       NativeFn
	fnName   string
	fnLength int
	data     Value
	// toPrim, when set, overrides ToPrimitive for this object (used to inject conversion results and errors).
	toPrim func(hint Hint) (Value, error)
}

// fixedClock is a ClockProvider with a fixed now, a fixed UTC offset, and an optional error.
type fixedClock struct {
	now         float64
	offset      float64
	designation string
	err         error
}

func (c *fixedClock) NowMS() (float64, error) { return c.now, c.err }

func (c *fixedClock) UTCOffsetMS(float64) (float64, string) { return c.offset, c.designation }

// testLocaleProvider implements LocaleProvider, recording calls and optionally failing.
type testLocaleProvider struct {
	dateErr     error
	numberErr   error
	dateCalls   int
	numberCalls int
	lastTags    []string
	lastDate    *DateLocaleOptions
	lastNumber  *NumberOptions
}

func (p *testLocaleProvider) FormatDate(t float64, tags []string, opts *DateLocaleOptions) (string, error) {
	p.dateCalls++
	p.lastTags = append([]string(nil), tags...)
	p.lastDate = opts
	if p.dateErr != nil {
		return "", p.dateErr
	}
	return "locale:" + strings.Join(tags, ",") + ":" + ISOString(t), nil
}

func (p *testLocaleProvider) FormatNumber(input Numeric, tags []string, opts *NumberOptions) (string, error) {
	p.numberCalls++
	p.lastTags = append([]string(nil), tags...)
	p.lastNumber = opts
	if p.numberErr != nil {
		return "", p.numberErr
	}
	return FormatNumber(input, tags, opts)
}

// testVM is a minimal in-memory implementation of VM for exercising the Date and locale built-ins.
type testVM struct {
	objects      map[ObjID]*testObj
	nextID       ObjID
	objectProto  ObjID
	dateProto    ObjID
	dateCtorID   ObjID
	ensureCalls  int
	clock        *fixedClock
	locale       *testLocaleProvider
	customLocale bool
	convertErr   error
	readingCalls int
	convertCalls int
	finishCalls  int
	resolveCalls int
	lastValidate bool
}

func newTestVM() *testVM {
	vm := &testVM{objects: map[ObjID]*testObj{}, nextID: 1}
	vm.objectProto = vm.NewPlainObject(0)
	Setup(vm)
	return vm
}

// newClockVM returns a testVM whose clock reads now with a fixed UTC offset.
func newClockVM(now, offset float64, designation string) *testVM {
	vm := newTestVM()
	vm.clock = &fixedClock{now: now, offset: offset, designation: designation}
	return vm
}

func (vm *testVM) alloc(obj *testObj) ObjID {
	id := vm.nextID
	vm.nextID++
	if obj.props == nil {
		obj.props = map[string]Value{}
	}
	vm.objects[id] = obj
	return id
}

func (vm *testVM) ObjectProto() ObjID { return vm.objectProto }

func (vm *testVM) NewPlainObject(proto ObjID) ObjID { return vm.alloc(&testObj{proto: proto}) }

func (vm *testVM) SetDateProto(proto ObjID) { vm.dateProto = proto }

func (vm *testVM) DateProto() ObjID { return vm.dateProto }

func (vm *testVM) EnsureDate() { vm.ensureCalls++ }

func (vm *testVM) NewCtor(name string, length int, fn NativeFn, proto ObjID, data Value) ObjID {
	id := vm.alloc(&testObj{fn: fn, fnName: name, fnLength: length, data: data})
	vm.objects[id].props["prototype"] = ObjValue(proto)
	vm.objects[proto].props["constructor"] = ObjValue(id)
	vm.dateCtorID = id
	return id
}

func (vm *testVM) DefineMethods(obj ObjID, methods []MethodSpec) {
	for _, m := range methods {
		vm.DefineMethod(obj, m.Name, m.Length, m.Fn)
	}
}

func (vm *testVM) DefineMethod(obj ObjID, name string, length int, fn NativeFn) {
	vm.objects[obj].props[name] = vm.NewNativeFn(name, length, fn, UndefValue())
}

func (vm *testVM) DefineHidden(obj ObjID, name string, val Value) { vm.objects[obj].props[name] = val }

func (vm *testVM) NewNativeFn(name string, length int, fn NativeFn, data Value) Value {
	return ObjValue(vm.alloc(&testObj{fn: fn, fnName: name, fnLength: length, data: data}))
}

func (vm *testVM) NativeData(callee ObjID) Value {
	if obj, ok := vm.objects[callee]; ok {
		return obj.data
	}
	return UndefValue()
}

func (vm *testVM) AllocDate(proto ObjID, t float64) ObjID {
	return vm.alloc(&testObj{proto: proto, isDate: true, time: t})
}

func (vm *testVM) DateTime(id ObjID) (float64, bool) {
	obj, ok := vm.objects[id]
	if !ok || !obj.isDate {
		return 0, false
	}
	return obj.time, true
}

func (vm *testVM) SetDateTime(id ObjID, t float64) { vm.objects[id].time = t }

func (vm *testVM) StringVal(s string) Value { return StrValue(s) }

func (vm *testVM) StringOf(v Value) (string, error) {
	switch v.Kind {
	case KindUndef, KindUninit:
		return "undefined", nil
	case KindNull:
		return "null", nil
	case KindBool:
		if v.Bool {
			return "true", nil
		}
		return "false", nil
	case KindNum:
		return NumToString(v.Num), nil
	case KindStr, KindBig:
		return v.Str, nil
	case KindSym:
		return "", vm.TypeError("Cannot convert a symbol to a string")
	default:
		if t, ok := vm.DateTime(v.Obj); ok {
			return Display(t), nil
		}
		return "[object Object]", nil
	}
}

func (vm *testVM) NumberOf(v Value) (float64, error) {
	switch v.Kind {
	case KindUndef, KindUninit:
		return math.NaN(), nil
	case KindNull:
		return 0, nil
	case KindBool:
		if v.Bool {
			return 1, nil
		}
		return 0, nil
	case KindNum:
		return v.Num, nil
	case KindStr:
		return StrToNum(v.Str), nil
	case KindBig:
		return 0, vm.TypeError("Cannot convert a BigInt value to a number")
	case KindSym:
		return 0, vm.TypeError("Cannot convert a symbol to a number")
	default:
		if t, ok := vm.DateTime(v.Obj); ok {
			return t, nil
		}
		return math.NaN(), nil
	}
}

func (vm *testVM) BigText(v Value) string { return v.Str }

func (vm *testVM) Truthy(v Value) bool {
	switch v.Kind {
	case KindUndef, KindUninit, KindNull:
		return false
	case KindBool:
		return v.Bool
	case KindNum:
		return v.Num != 0 && !math.IsNaN(v.Num)
	case KindStr:
		return v.Str != ""
	case KindBig:
		return v.Str != "0"
	default:
		return true
	}
}

// Convert applies ToPrimitive in place: hints[i] for values[i], or hints[0] for all when repeatHint is set.
func (vm *testVM) Convert(hints []Hint, values []Value, repeatHint bool) error {
	vm.convertCalls++
	if vm.convertErr != nil {
		return vm.convertErr
	}
	for i, v := range values {
		if v.Kind != KindObj {
			continue
		}
		hint := HintDefault
		switch {
		case repeatHint && len(hints) > 0:
			hint = hints[0]
		case i < len(hints):
			hint = hints[i]
		}
		obj := vm.objects[v.Obj]
		switch {
		case obj != nil && obj.toPrim != nil:
			prim, err := obj.toPrim(hint)
			if err != nil {
				return err
			}
			values[i] = prim
		case obj != nil && obj.isDate:
			if hint == HintNumber {
				values[i] = NumValue(obj.time)
			} else {
				values[i] = StrValue(Display(obj.time))
			}
		default:
			values[i] = StrValue("[object Object]")
		}
	}
	return nil
}

func (vm *testVM) FinishConversion(val Value, err error) (Value, error) {
	vm.finishCalls++
	return val, err
}

func (vm *testVM) Reading(fn func() error) error {
	vm.readingCalls++
	return fn()
}

func (vm *testVM) ArrayItems(id ObjID) ([]Value, bool) {
	obj, ok := vm.objects[id]
	if !ok || !obj.isArray {
		return nil, false
	}
	return obj.items, true
}

func (vm *testVM) GetProp(id ObjID, name string) Value {
	for cur := id; cur != 0; {
		obj, ok := vm.objects[cur]
		if !ok {
			break
		}
		if getter, ok := obj.getters[name]; ok {
			return getter()
		}
		if v, ok := obj.props[name]; ok {
			return v
		}
		cur = obj.proto
	}
	return UndefValue()
}

func (vm *testVM) HasProp(id ObjID, name string) bool {
	obj, ok := vm.objects[id]
	if !ok {
		return false
	}
	if _, ok := obj.getters[name]; ok {
		return true
	}
	_, ok = obj.props[name]
	return ok
}

func (vm *testVM) RangeError(msg string) error { return &testError{name: "RangeError", message: msg} }

func (vm *testVM) TypeError(msg string) error { return &testError{name: "TypeError", message: msg} }

func (vm *testVM) Error(msg string) error { return &testError{name: "Error", message: msg} }

func (vm *testVM) IncompatibleReceiver(method string, _ Value) error {
	return vm.TypeError(method + " called on incompatible receiver")
}

func (vm *testVM) Clock() ClockProvider {
	if vm.clock == nil {
		return nil
	}
	return vm.clock
}

func (vm *testVM) Locale() LocaleProvider {
	if vm.locale == nil {
		return nil
	}
	return vm.locale
}

func (vm *testVM) HasCustomLocale() bool { return vm.customLocale }

func (vm *testVM) ResolveDateLocale(t float64, req *DateLocaleRequest, validateZone bool) (*DateLocaleOptions, bool, error) {
	vm.resolveCalls++
	vm.lastValidate = validateZone
	if _, err := localeOf(req.Tags); err != nil {
		return nil, false, err
	}
	opts := req.Options
	if f := opts.FractionalSecondDigits; f != nil && (math.IsNaN(*f) || *f < 1 || *f > 3) {
		return nil, false, NewRangeError("fractionalSecondDigits is out of range")
	}
	if opts.Hour12 != nil && opts.HourCycle != nil && *opts.HourCycle == "bogus" {
		return nil, false, NewTypeError("hourCycle is bogus")
	}
	if validateZone && opts.TimeZone != nil && *opts.TimeZone == "Mars/Base" {
		return nil, false, NewRangeError("Invalid time zone specified: Mars/Base")
	}
	if opts.TimeZone != nil && *opts.TimeZone == "Fail/Plain" {
		return nil, false, errors.New("plain failure")
	}
	return &opts, isFinite(t), nil
}

// ---------- test helpers ----------

// newArray allocates an array object holding items.
func (vm *testVM) newArray(items ...Value) Value {
	return ObjValue(vm.alloc(&testObj{proto: vm.objectProto, isArray: true, items: items}))
}

// newObject allocates a plain object with the given properties.
func (vm *testVM) newObject(props map[string]Value) Value {
	id := vm.alloc(&testObj{proto: vm.objectProto})
	for k, v := range props {
		vm.objects[id].props[k] = v
	}
	return ObjValue(id)
}

// newPrimObject allocates an object whose ToPrimitive is conv.
func (vm *testVM) newPrimObject(conv func(Hint) (Value, error)) Value {
	return ObjValue(vm.alloc(&testObj{proto: vm.objectProto, toPrim: conv}))
}

// method returns the function object stored under name on obj.
func (vm *testVM) method(t *testing.T, obj ObjID, name string) (ObjID, *testObj) {
	t.Helper()
	v, ok := vm.objects[obj].props[name]
	if !ok || v.Kind != KindObj || vm.objects[v.Obj].fn == nil {
		t.Fatalf("method %q not found", name)
	}
	return v.Obj, vm.objects[v.Obj]
}

// callProto invokes Date.prototype[name] with this and args.
func (vm *testVM) callProto(t *testing.T, name string, this Value, args ...Value) (Value, error) {
	t.Helper()
	id, fn := vm.method(t, vm.dateProto, name)
	return fn.fn(vm, this, args, id)
}

// callStatic invokes Date[name] with args.
func (vm *testVM) callStatic(t *testing.T, name string, args ...Value) (Value, error) {
	t.Helper()
	id, fn := vm.method(t, vm.dateCtorID, name)
	return fn.fn(vm, UndefValue(), args, id)
}

// construct invokes new Date(...args).
func (vm *testVM) construct(t *testing.T, args ...Value) (Value, error) {
	t.Helper()
	return vm.objects[vm.dateCtorID].fn(vm, UninitValue(), args, vm.dateCtorID)
}

// mustDate invokes new Date(...args) and returns the new object's time value.
func (vm *testVM) mustDate(t *testing.T, args ...Value) (Value, float64) {
	t.Helper()
	v, err := vm.construct(t, args...)
	if err != nil {
		t.Fatalf("new Date(%v) error: %v", args, err)
	}
	tv, ok := TimeOf(vm, v)
	if !ok {
		t.Fatalf("new Date(%v) did not return a Date: %+v", args, v)
	}
	return v, tv
}

func nums(xs ...float64) []Value {
	out := make([]Value, len(xs))
	for i, x := range xs {
		out[i] = NumValue(x)
	}
	return out
}

func sameNumber(a, b float64) bool {
	if math.IsNaN(a) || math.IsNaN(b) {
		return math.IsNaN(a) && math.IsNaN(b)
	}
	return a == b && math.Signbit(a) == math.Signbit(b)
}

func wantNum(t *testing.T, label string, v Value, err error, want float64) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: unexpected error %v", label, err)
	}
	if v.Kind != KindNum || !sameNumber(v.Num, want) {
		t.Fatalf("%s = %+v, want %v", label, v, want)
	}
}

func wantStr(t *testing.T, label string, v Value, err error, want string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: unexpected error %v", label, err)
	}
	if v.Kind != KindStr || v.Str != want {
		t.Fatalf("%s = %+v, want %q", label, v, want)
	}
}

func wantErr(t *testing.T, label string, err error, name, contains string) {
	t.Helper()
	var te *testError
	if !errors.As(err, &te) || te.name != name || !strings.Contains(te.message, contains) {
		t.Fatalf("%s: err = %v, want %s containing %q", label, err, name, contains)
	}
}

func strPtr(s string) *string { return &s }

const (
	// sampleUTC is 2020-01-15T10:30:45.123Z, a Wednesday.
	sampleUTC = 1_579_084_245_123.0
	// twoHoursMS is a +02:00 UTC offset in milliseconds.
	twoHoursMS = 2 * msPerHour
)

// utcMS returns the epoch milliseconds of a UTC calendar time (month is 1-12), independent of this package.
func utcMS(year, month, day, hour, minute, sec, ms int) float64 {
	return float64(time.Date(year, time.Month(month), day, hour, minute, sec, ms*int(time.Millisecond), time.UTC).UnixMilli())
}

// ---------- time model ----------

func TestTimeClip(t *testing.T) {
	cases := []struct {
		in, want float64
	}{
		{math.NaN(), math.NaN()},
		{math.Inf(1), math.NaN()},
		{math.Inf(-1), math.NaN()},
		{MaxTimeMS, MaxTimeMS},
		{-MaxTimeMS, -MaxTimeMS},
		{MaxTimeMS + 1, math.NaN()},
		{-MaxTimeMS - 1, math.NaN()},
		{1.9, 1},
		{-1.9, -1},
		{-0.5, 0},
		{math.Copysign(0, -1), 0},
	}
	for _, tc := range cases {
		if got := TimeClip(tc.in); !sameNumber(got, tc.want) {
			t.Errorf("TimeClip(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestISOStringAndDisplay(t *testing.T) {
	cases := []struct {
		t    float64
		want string
	}{
		{0, "1970-01-01T00:00:00.000Z"},
		{sampleUTC, "2020-01-15T10:30:45.123Z"},
		{-1, "1969-12-31T23:59:59.999Z"},
		{MaxTimeMS, "+275760-09-13T00:00:00.000Z"},
		{-MaxTimeMS, "-271821-04-20T00:00:00.000Z"},
		{-62_167_219_200_000, "0000-01-01T00:00:00.000Z"},
		{-62_198_755_200_000, "-000001-01-01T00:00:00.000Z"},
		{253_402_300_800_000, "+010000-01-01T00:00:00.000Z"},
		{utcMS(2020, 2, 29, 23, 59, 59, 999), "2020-02-29T23:59:59.999Z"},
	}
	for _, tc := range cases {
		if got := ISOString(tc.t); got != tc.want {
			t.Errorf("ISOString(%v) = %q, want %q", tc.t, got, tc.want)
		}
		if got := Display(tc.t); got != tc.want {
			t.Errorf("Display(%v) = %q, want %q", tc.t, got, tc.want)
		}
	}
	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if got := Display(bad); got != "Invalid Date" {
			t.Errorf("Display(%v) = %q, want Invalid Date", bad, got)
		}
	}
}

func TestCivilDaysRoundTrip(t *testing.T) {
	for _, dayNum := range []int64{-1_000_000, -719_468, -1, 0, 1, 18_276, 2_932_896, 100_000_000} {
		y, m, d := civilFromDays(dayNum)
		if back := daysFromCivil(y, m+1, d); back != dayNum {
			t.Errorf("round trip of day %d via (%d, %d, %d) = %d", dayNum, y, m, d, back)
		}
	}
	if got := daysFromCivil(2020, 1, 15); float64(got)*MSPerDay != utcMS(2020, 1, 15, 0, 0, 0, 0) {
		t.Errorf("daysFromCivil(2020, 1, 15) = %d", got)
	}
	if !math.IsNaN(makeDay(maxCivilYearMagnitude+1, 0, 1)) || !math.IsNaN(makeDay(0, math.NaN(), 1)) {
		t.Error("makeDay should be NaN for out-of-range years and non-finite components")
	}
	if !math.IsNaN(makeDate(1e305, 0)) || !math.IsNaN(makeDate(math.Inf(1), 0)) {
		t.Error("makeDate should be NaN for non-finite results")
	}
	if !math.IsNaN(makeTime(1, math.Inf(1), 0, 0)) {
		t.Error("makeTime should be NaN for non-finite components")
	}
	if got := makeTime(1.9, 2.9, 3.9, 4.9); got != msPerHour+2*msPerMinute+3*msPerSecond+4 {
		t.Errorf("makeTime truncation = %v", got)
	}
	if !math.IsNaN(localTime(math.NaN(), nil)) || !math.IsNaN(utc(math.Inf(1), nil)) {
		t.Error("localTime/utc should propagate non-finite times")
	}
}

func TestFromComponents(t *testing.T) {
	cases := []struct {
		name string
		in   []float64
		want float64
	}{
		{"no components", nil, math.NaN()},
		{"year only", []float64{2020}, utcMS(2020, 1, 1, 0, 0, 0, 0)},
		{"two-digit year", []float64{99}, utcMS(1999, 1, 1, 0, 0, 0, 0)},
		{"year zero", []float64{0, 5}, utcMS(1900, 6, 1, 0, 0, 0, 0)},
		{"fractional two-digit year", []float64{99.9, 11, 31}, utcMS(1999, 12, 31, 0, 0, 0, 0)},
		{"year 100 is literal", []float64{100, 0}, -59_011_459_200_000},
		{"negative year", []float64{-1, 0}, -62_198_755_200_000},
		{"all seven", []float64{2020, 0, 15, 10, 30, 45, 123}, sampleUTC},
		{"month overflow", []float64{2020, 13, 1}, utcMS(2021, 2, 1, 0, 0, 0, 0)},
		{"negative month", []float64{2020, -1, 1}, utcMS(2019, 12, 1, 0, 0, 0, 0)},
		{"day zero", []float64{2020, 2, 0}, utcMS(2020, 2, 29, 0, 0, 0, 0)},
		{"hour overflow", []float64{2020, 0, 1, 25}, utcMS(2020, 1, 2, 1, 0, 0, 0)},
		{"NaN year", []float64{math.NaN(), 0}, math.NaN()},
		{"infinite month", []float64{2020, math.Inf(1)}, math.NaN()},
		{"huge year", []float64{1e9, 0}, math.NaN()},
	}
	for _, tc := range cases {
		if got := FromComponents(tc.in); !sameNumber(got, tc.want) {
			t.Errorf("%s: FromComponents(%v) = %v, want %v", tc.name, tc.in, got, tc.want)
		}
	}
}

// ---------- clocks and offsets ----------

func TestSystemClock(t *testing.T) {
	before := float64(time.Now().UnixMilli())
	now := SystemNowMS()
	after := float64(time.Now().UnixMilli())
	if now < before || now > after {
		t.Fatalf("SystemNowMS() = %v, want within [%v, %v]", now, before, after)
	}

	_, wantOffset := time.Unix(0, 0).In(time.Local).Zone()
	offset, name := SystemUTCOffsetMS(0)
	if offset != float64(wantOffset)*msPerSecond || name == "" {
		t.Fatalf("SystemUTCOffsetMS(0) = (%v, %q), want offset %v", offset, name, wantOffset*1000)
	}
	// Extreme time values are clamped rather than overflowing.
	for _, extreme := range []float64{MaxTimeMS * 10, -MaxTimeMS * 10} {
		if off, zone := SystemUTCOffsetMS(extreme); math.Abs(off) > MaxOffsetMS || zone == "" {
			t.Errorf("SystemUTCOffsetMS(%v) = (%v, %q)", extreme, off, zone)
		}
	}
}

func TestNowMS(t *testing.T) {
	vm := newClockVM(sampleUTC, 0, "UTC")
	if got, err := NowMS(vm); err != nil || got != sampleUTC {
		t.Fatalf("NowMS(clock) = (%v, %v)", got, err)
	}

	vm.clock.err = errors.New("clock stopped")
	_, err := NowMS(vm)
	wantErr(t, "NowMS(failing clock)", err, "Error", "clock stopped")

	vm.clock = nil
	before := SystemNowMS()
	got, err := NowMS(vm)
	if err != nil || got < before || got > SystemNowMS() {
		t.Fatalf("NowMS(no clock) = (%v, %v)", got, err)
	}
}

func TestClockUTCOffsetMS(t *testing.T) {
	cases := []struct {
		name       string
		offset     float64
		zone       string
		wantOffset float64
		wantZone   string
	}{
		{"passthrough", twoHoursMS, "EET", twoHoursMS, "EET"},
		{"NaN falls back to UTC", math.NaN(), "XYZ", 0, "UTC"},
		{"infinite falls back to UTC", math.Inf(-1), "XYZ", 0, "UTC"},
		{"clamped high", MaxOffsetMS + 1, "HI", MaxOffsetMS, "HI"},
		{"clamped low", -MaxOffsetMS - 1, "LO", -MaxOffsetMS, "LO"},
	}
	for _, tc := range cases {
		clock := &fixedClock{offset: tc.offset, designation: tc.zone}
		gotOffset, gotZone := ClockUTCOffsetMS(0, clock)
		if gotOffset != tc.wantOffset || gotZone != tc.wantZone {
			t.Errorf("%s: ClockUTCOffsetMS = (%v, %q), want (%v, %q)", tc.name, gotOffset, gotZone, tc.wantOffset, tc.wantZone)
		}
	}
}

// ---------- Setup and Date objects ----------

func TestSetupInstallsDateBuiltins(t *testing.T) {
	vm := newTestVM()
	ctor := vm.objects[vm.dateCtorID]
	if ctor.fnName != "Date" || ctor.fnLength != maxDateCtorArgs {
		t.Fatalf("Date constructor = %q/%d", ctor.fnName, ctor.fnLength)
	}
	if ctor.props["prototype"] != ObjValue(vm.dateProto) || vm.objects[vm.dateProto].proto != vm.objectProto {
		t.Fatal("Date.prototype is not linked to Object.prototype")
	}
	statics := map[string]int{"now": 0, "parse": 1, "UTC": 7}
	for name, length := range statics {
		if _, fn := vm.method(t, vm.dateCtorID, name); fn.fnLength != length {
			t.Errorf("Date.%s.length = %d, want %d", name, fn.fnLength, length)
		}
	}
	protoMethods := map[string]int{
		"getTime": 0, "valueOf": 0, "toISOString": 0, "toJSON": 1, "toString": 0,
		"toDateString": 0, "toTimeString": 0, "toUTCString": 0, "toGMTString": 0,
		"toLocaleString": 0, "toLocaleDateString": 0, "toLocaleTimeString": 0, "getTimezoneOffset": 0,
	}
	for _, name := range dateGetters {
		protoMethods[name] = 0
	}
	for _, spec := range dateSetters {
		protoMethods[spec.name] = spec.length
	}
	for name, length := range protoMethods {
		if _, fn := vm.method(t, vm.dateProto, name); fn.fnLength != length || fn.fnName != name {
			t.Errorf("Date.prototype.%s = %q/%d, want length %d", name, fn.fnName, fn.fnLength, length)
		}
	}
}

func TestNewDateAndTimeOf(t *testing.T) {
	vm := newTestVM()
	d := NewDate(vm, sampleUTC)
	if vm.ensureCalls != 1 || vm.objects[d.Obj].proto != vm.dateProto {
		t.Fatalf("NewDate did not ensure Date or set prototype: ensure=%d", vm.ensureCalls)
	}
	if got, ok := TimeOf(vm, d); !ok || got != sampleUTC {
		t.Fatalf("TimeOf(date) = (%v, %v)", got, ok)
	}
	for _, v := range []Value{NumValue(1), StrValue("x"), UndefValue(), vm.newObject(nil)} {
		if _, ok := TimeOf(vm, v); ok {
			t.Errorf("TimeOf(%+v) reported a Date", v)
		}
	}
}

// ---------- Date constructor ----------

func TestDateCalledAsFunction(t *testing.T) {
	vm := newClockVM(sampleUTC, twoHoursMS, "EET")
	got, err := vm.objects[vm.dateCtorID].fn(vm, UndefValue(), nums(2000, 1), vm.dateCtorID)
	wantStr(t, "Date()", got, err, "2020-01-15T10:30:45.123Z")

	vm.clock.err = errors.New("no time")
	_, err = vm.objects[vm.dateCtorID].fn(vm, UndefValue(), nil, vm.dateCtorID)
	wantErr(t, "Date() with failing clock", err, "Error", "no time")

	vm.clock = nil
	got, err = vm.objects[vm.dateCtorID].fn(vm, UndefValue(), nil, vm.dateCtorID)
	if err != nil || math.IsNaN(Parse(got.Str, nil)) {
		t.Fatalf("Date() with host clock = (%+v, %v)", got, err)
	}
}

func TestDateConstructorZeroAndOneArg(t *testing.T) {
	vm := newClockVM(sampleUTC+0.7, twoHoursMS, "EET")
	if _, tv := vm.mustDate(t); tv != sampleUTC {
		t.Fatalf("new Date() = %v, want clipped now %v", tv, sampleUTC)
	}
	finishBefore := vm.finishCalls
	vm.clock.err = errors.New("clock failure")
	_, err := vm.construct(t)
	wantErr(t, "new Date() failing clock", err, "Error", "clock failure")
	if vm.finishCalls != finishBefore+1 {
		t.Fatal("new Date() error path did not finish conversion")
	}
	vm.clock.err = nil

	oneArg := []struct {
		name string
		arg  Value
		want float64
	}{
		{"number", NumValue(sampleUTC), sampleUTC},
		{"fractional number", NumValue(1.9), 1},
		{"max time", NumValue(MaxTimeMS), MaxTimeMS},
		{"beyond max time", NumValue(MaxTimeMS + 1), math.NaN()},
		{"NaN", NumValue(math.NaN()), math.NaN()},
		{"Infinity", NumValue(math.Inf(1)), math.NaN()},
		{"ISO string", StrValue("2020-01-15T10:30:45.123Z"), sampleUTC},
		{"date-only string is UTC", StrValue("2020-01-15"), utcMS(2020, 1, 15, 0, 0, 0, 0)},
		{"invalid string", StrValue("not a date"), math.NaN()},
		{"boolean", BoolValue(true), 1},
		{"null", NullValue(), 0},
		{"undefined", UndefValue(), math.NaN()},
		{"string-valued object", vm.newPrimObject(func(Hint) (Value, error) { return StrValue("2020-01-15T10:30:45.123Z"), nil }), sampleUTC},
		{"number-valued object", vm.newPrimObject(func(Hint) (Value, error) { return NumValue(42), nil }), 42},
	}
	for _, tc := range oneArg {
		if _, tv := vm.mustDate(t, tc.arg); !sameNumber(tv, tc.want) {
			t.Errorf("new Date(%s) = %v, want %v", tc.name, tv, tc.want)
		}
	}

	// A Date argument is cloned by time value, without ToPrimitive.
	original := NewDate(vm, sampleUTC)
	convertBefore := vm.convertCalls
	clone, tv := vm.mustDate(t, original)
	if tv != sampleUTC || clone.Obj == original.Obj || vm.convertCalls != convertBefore {
		t.Fatalf("new Date(date) = (%v, same=%v, converted=%v)", tv, clone.Obj == original.Obj, vm.convertCalls != convertBefore)
	}

	// Conversion failures propagate.
	_, err = vm.construct(t, vm.newPrimObject(func(Hint) (Value, error) { return Value{}, vm.TypeError("boom") }))
	wantErr(t, "new Date(throwing object)", err, "TypeError", "boom")
	_, err = vm.construct(t, BigValue("10"))
	wantErr(t, "new Date(bigint)", err, "TypeError", "BigInt")
}

func TestDateConstructorComponents(t *testing.T) {
	vm := newClockVM(0, twoHoursMS, "EET")
	cases := []struct {
		name string
		args []Value
		want float64
	}{
		{"year and month", nums(2020, 0), utcMS(2020, 1, 1, 0, 0, 0, 0) - twoHoursMS},
		{"three", nums(2020, 0, 15), utcMS(2020, 1, 15, 0, 0, 0, 0) - twoHoursMS},
		{"four", nums(2020, 0, 15, 12), utcMS(2020, 1, 15, 10, 0, 0, 0)},
		{"five", nums(2020, 0, 15, 12, 30), utcMS(2020, 1, 15, 10, 30, 0, 0)},
		{"six", nums(2020, 0, 15, 12, 30, 45), utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"seven", nums(2020, 0, 15, 12, 30, 45, 123), sampleUTC},
		{"extra ignored", nums(2020, 0, 15, 12, 30, 45, 123, 999), sampleUTC},
		{"two-digit year", nums(99, 11, 31), utcMS(1999, 12, 31, 0, 0, 0, 0) - twoHoursMS},
		{"year 0 maps to 1900", nums(0, 0), utcMS(1900, 1, 1, 0, 0, 0, 0) - twoHoursMS},
		{"NaN component", nums(2020, math.NaN()), math.NaN()},
		{"infinite component", nums(2020, 0, math.Inf(1)), math.NaN()},
		{"out of range", nums(275760, 8, 14), math.NaN()},
		{"string components", []Value{StrValue("2020"), StrValue("0"), StrValue("15")}, utcMS(2020, 1, 15, 0, 0, 0, 0) - twoHoursMS},
	}
	for _, tc := range cases {
		if _, tv := vm.mustDate(t, tc.args...); !sameNumber(tv, tc.want) {
			t.Errorf("new Date(%s) = %v, want %v", tc.name, tv, tc.want)
		}
	}

	vm.convertErr = vm.TypeError("cannot convert")
	_, err := vm.construct(t, nums(2020, 1)...)
	wantErr(t, "new Date(components) conversion failure", err, "TypeError", "cannot convert")
	vm.convertErr = nil
	_, err = vm.construct(t, NumValue(2020), SymValue())
	wantErr(t, "new Date(2020, symbol)", err, "TypeError", "symbol")
}

// ---------- Date statics ----------

func TestDateNowParseUTC(t *testing.T) {
	vm := newClockVM(sampleUTC+0.5, 0, "UTC")
	got, err := vm.callStatic(t, "now")
	wantNum(t, "Date.now()", got, err, sampleUTC)
	vm.clock.err = errors.New("halted")
	_, err = vm.callStatic(t, "now")
	wantErr(t, "Date.now() failing clock", err, "Error", "halted")
	vm.clock.err = nil

	got, err = vm.callStatic(t, "parse", StrValue("2020-01-15T10:30:45.123Z"))
	wantNum(t, "Date.parse(iso)", got, err, sampleUTC)
	got, err = vm.callStatic(t, "parse")
	wantNum(t, "Date.parse()", got, err, math.NaN())
	_, err = vm.callStatic(t, "parse", SymValue())
	wantErr(t, "Date.parse(symbol)", err, "TypeError", "symbol")

	utcCases := []struct {
		name string
		args []Value
		want float64
	}{
		{"no args", nil, math.NaN()},
		{"year", nums(2020), utcMS(2020, 1, 1, 0, 0, 0, 0)},
		{"two-digit year", nums(99, 11, 31), utcMS(1999, 12, 31, 0, 0, 0, 0)},
		{"seven", nums(2020, 0, 15, 10, 30, 45, 123), sampleUTC},
		{"leap day", nums(2020, 1, 29), utcMS(2020, 2, 29, 0, 0, 0, 0)},
		{"NaN", nums(math.NaN()), math.NaN()},
		{"beyond range", nums(275760, 8, 13, 0, 0, 0, 1), math.NaN()},
	}
	for _, tc := range utcCases {
		got, err := vm.callStatic(t, "UTC", tc.args...)
		wantNum(t, "Date.UTC("+tc.name+")", got, err, tc.want)
	}
	vm.convertErr = vm.RangeError("bad convert")
	_, err = vm.callStatic(t, "UTC", nums(2020)...)
	wantErr(t, "Date.UTC conversion failure", err, "RangeError", "bad convert")
}

// ---------- getters ----------

func TestDateGetters(t *testing.T) {
	vm := newClockVM(0, twoHoursMS, "EET")
	d := NewDate(vm, sampleUTC)
	want := map[string]float64{
		"getFullYear": 2020, "getMonth": 0, "getDate": 15, "getDay": 3,
		"getHours": 12, "getMinutes": 30, "getSeconds": 45, "getMilliseconds": 123,
		"getUTCFullYear": 2020, "getUTCMonth": 0, "getUTCDate": 15, "getUTCDay": 3,
		"getUTCHours": 10, "getUTCMinutes": 30, "getUTCSeconds": 45, "getUTCMilliseconds": 123,
		"getTimezoneOffset": -120, "getTime": sampleUTC, "valueOf": sampleUTC,
	}
	for name, w := range want {
		got, err := vm.callProto(t, name, d)
		wantNum(t, name, got, err, w)
	}

	// Local time crosses midnight into the next day, month, and year.
	newYear := NewDate(vm, utcMS(2019, 12, 31, 23, 0, 0, 0))
	localWant := map[string]float64{"getFullYear": 2020, "getMonth": 0, "getDate": 1, "getDay": 3, "getHours": 1}
	utcWant := map[string]float64{"getUTCFullYear": 2019, "getUTCMonth": 11, "getUTCDate": 31, "getUTCDay": 2, "getUTCHours": 23}
	for _, set := range []map[string]float64{localWant, utcWant} {
		for name, w := range set {
			got, err := vm.callProto(t, name, newYear)
			wantNum(t, name+" across midnight", got, err, w)
		}
	}

	// Negative offsets and pre-epoch times.
	west := newClockVM(0, -5*msPerHour-30*msPerMinute, "XST")
	pre := NewDate(west, -1)
	for name, w := range map[string]float64{
		"getHours": 18, "getMinutes": 29, "getMilliseconds": 999, "getUTCFullYear": 1969,
		"getUTCDay": 3, "getTimezoneOffset": 330,
	} {
		got, err := west.callProto(t, name, pre)
		wantNum(t, name+" pre-epoch", got, err, w)
	}

	// Invalid dates read NaN, and non-Date receivers are rejected.
	invalid := NewDate(vm, math.NaN())
	for _, name := range append(dateGetters[:], "getTimezoneOffset") {
		got, err := vm.callProto(t, name, invalid)
		wantNum(t, name+" invalid", got, err, math.NaN())
		_, err = vm.callProto(t, name, vm.newObject(nil))
		wantErr(t, name+" receiver", err, "TypeError", "Date.prototype."+name)
	}
	got, err := vm.callProto(t, "getTime", invalid)
	wantNum(t, "getTime invalid", got, err, math.NaN())
	_, err = vm.callProto(t, "getTime", NumValue(sampleUTC))
	wantErr(t, "getTime receiver", err, "TypeError", "Date.prototype.getTime")
}

func TestDateGetterWithoutNativeData(t *testing.T) {
	vm := newClockVM(0, 0, "UTC")
	d := NewDate(vm, sampleUTC)
	// A callee without numeric data dispatches as the first getter and setter.
	got, err := dateGetter(vm, d, nil, 0)
	wantNum(t, "dateGetter default", got, err, 2020)
	got, err = dateSetter(vm, d, nums(5), 0)
	wantNum(t, "dateSetter default (setTime)", got, err, 5)
}

// ---------- setters ----------

func TestDateSetters(t *testing.T) {
	vm := newClockVM(0, twoHoursMS, "EET")
	cases := []struct {
		name string
		args []Value
		want float64
	}{
		{"setTime", nums(5), 5},
		{"setTime", []Value{StrValue("10")}, 10},
		{"setTime", nil, math.NaN()},
		{"setTime", nums(MaxTimeMS + 1), math.NaN()},
		{"setMilliseconds", nums(0), sampleUTC - 123},
		{"setUTCMilliseconds", nums(999), sampleUTC + 876},
		{"setMilliseconds", nums(1000), sampleUTC - 123 + 1000},
		{"setSeconds", nums(5), utcMS(2020, 1, 15, 10, 30, 5, 123)},
		{"setSeconds", nums(5, 6), utcMS(2020, 1, 15, 10, 30, 5, 6)},
		{"setUTCSeconds", nums(59, 0), utcMS(2020, 1, 15, 10, 30, 59, 0)},
		{"setMinutes", nums(1), utcMS(2020, 1, 15, 10, 1, 45, 123)},
		{"setMinutes", nums(1, 2, 3), utcMS(2020, 1, 15, 10, 1, 2, 3)},
		{"setUTCMinutes", nums(0, 0), utcMS(2020, 1, 15, 10, 0, 0, 123)},
		{"setHours", nums(23, 59, 59, 999), utcMS(2020, 1, 15, 21, 59, 59, 999)},
		{"setHours", nums(1), utcMS(2020, 1, 14, 23, 30, 45, 123)},
		{"setUTCHours", nums(0), utcMS(2020, 1, 15, 0, 30, 45, 123)},
		{"setUTCHours", nums(24), utcMS(2020, 1, 16, 0, 30, 45, 123)},
		{"setDate", nums(31), utcMS(2020, 1, 31, 10, 30, 45, 123)},
		{"setDate", nums(0), utcMS(2019, 12, 31, 10, 30, 45, 123)},
		{"setDate", nums(1, 99), utcMS(2020, 1, 1, 10, 30, 45, 123)},
		{"setUTCDate", nums(1), utcMS(2020, 1, 1, 10, 30, 45, 123)},
		{"setMonth", nums(1, 29), utcMS(2020, 2, 29, 10, 30, 45, 123)},
		{"setMonth", nums(12), utcMS(2021, 1, 15, 10, 30, 45, 123)},
		{"setUTCMonth", nums(11), utcMS(2020, 12, 15, 10, 30, 45, 123)},
		{"setUTCMonth", nums(1, 30), utcMS(2020, 3, 1, 10, 30, 45, 123)},
		{"setFullYear", nums(2021), utcMS(2021, 1, 15, 10, 30, 45, 123)},
		{"setFullYear", nums(2021, 5, 6), utcMS(2021, 6, 6, 10, 30, 45, 123)},
		{"setUTCFullYear", nums(2000), utcMS(2000, 1, 15, 10, 30, 45, 123)},
		{"setUTCFullYear", nums(300000), math.NaN()},
		{"setMilliseconds", nil, math.NaN()},
		{"setHours", nums(math.NaN()), math.NaN()},
	}
	for _, tc := range cases {
		d := NewDate(vm, sampleUTC)
		got, err := vm.callProto(t, tc.name, d, tc.args...)
		wantNum(t, fmt.Sprintf("%s(%v)", tc.name, tc.args), got, err, tc.want)
		if stored, _ := TimeOf(vm, d); !sameNumber(stored, tc.want) {
			t.Errorf("%s(%v) stored %v, want %v", tc.name, tc.args, stored, tc.want)
		}
	}
}

func TestDateSettersOnInvalidDate(t *testing.T) {
	vm := newClockVM(0, twoHoursMS, "EET")
	for _, spec := range dateSetters[1:13] {
		d := NewDate(vm, math.NaN())
		conversions := 0
		arg := vm.newPrimObject(func(Hint) (Value, error) { conversions++; return NumValue(1), nil })
		got, err := vm.callProto(t, spec.name, d, arg)
		wantNum(t, spec.name+" on invalid date", got, err, math.NaN())
		if conversions != 1 {
			t.Errorf("%s converted its argument %d times, want 1", spec.name, conversions)
		}
		if stored, _ := TimeOf(vm, d); !math.IsNaN(stored) {
			t.Errorf("%s changed an invalid date to %v", spec.name, stored)
		}
	}

	// setFullYear and setUTCFullYear resurrect an invalid date from +0.
	d := NewDate(vm, math.NaN())
	got, err := vm.callProto(t, "setFullYear", d, nums(2020)...)
	wantNum(t, "setFullYear on invalid date", got, err, utcMS(2020, 1, 1, 0, 0, 0, 0)-twoHoursMS)
	d = NewDate(vm, math.NaN())
	got, err = vm.callProto(t, "setUTCFullYear", d, nums(2020, 1, 29)...)
	wantNum(t, "setUTCFullYear on invalid date", got, err, utcMS(2020, 2, 29, 0, 0, 0, 0))
	d = NewDate(vm, math.NaN())
	got, err = vm.callProto(t, "setTime", d, nums(7)...)
	wantNum(t, "setTime on invalid date", got, err, 7)
}

func TestDateSetterErrors(t *testing.T) {
	vm := newClockVM(0, 0, "UTC")
	_, err := vm.callProto(t, "setHours", vm.newObject(nil), nums(1)...)
	wantErr(t, "setHours receiver", err, "TypeError", "Date.prototype.setHours")

	d := NewDate(vm, sampleUTC)
	finishBefore := vm.finishCalls
	_, err = vm.callProto(t, "setMinutes", d, vm.newPrimObject(func(Hint) (Value, error) {
		return Value{}, vm.TypeError("valueOf threw")
	}))
	wantErr(t, "setMinutes throwing argument", err, "TypeError", "valueOf threw")
	if vm.finishCalls != finishBefore+1 {
		t.Fatal("setter error path did not finish conversion")
	}
	_, err = vm.callProto(t, "setSeconds", d, SymValue())
	wantErr(t, "setSeconds(symbol)", err, "TypeError", "symbol")
	if stored, _ := TimeOf(vm, d); stored != sampleUTC {
		t.Fatalf("failed setter changed the date to %v", stored)
	}
}

// ---------- string formatting ----------

func TestDateStringFormatting(t *testing.T) {
	vm := newClockVM(0, twoHoursMS, "EET")
	d := NewDate(vm, sampleUTC)
	cases := map[string]string{
		"toISOString":  "2020-01-15T10:30:45.123Z",
		"toJSON":       "2020-01-15T10:30:45.123Z",
		"toString":     "2020-01-15T10:30:45.123Z",
		"toDateString": "Wed Jan 15 2020",
		"toTimeString": "12:30:45 GMT+0200 (EET)",
		"toUTCString":  "Wed, 15 Jan 2020 10:30:45 GMT",
		"toGMTString":  "Wed, 15 Jan 2020 10:30:45 GMT",
	}
	for name, want := range cases {
		got, err := vm.callProto(t, name, d)
		wantStr(t, name, got, err, want)
	}

	// Zone names for UTC-like designations and negative offsets.
	zoneCases := []struct {
		offset float64
		zone   string
		want   string
	}{
		{0, "UTC", "10:30:45 GMT+0000 (Coordinated Universal Time)"},
		{0, "Z", "10:30:45 GMT+0000 (Coordinated Universal Time)"},
		{0, "GMT", "10:30:45 GMT+0000 (Greenwich Mean Time)"},
		{msPerHour, "GMT", "11:30:45 GMT+0100 (GMT)"},
		{-5*msPerHour - 30*msPerMinute, "XST", "05:00:45 GMT-0530 (XST)"},
	}
	for _, tc := range zoneCases {
		zvm := newClockVM(0, tc.offset, tc.zone)
		got, err := zvm.callProto(t, "toTimeString", NewDate(zvm, sampleUTC))
		wantStr(t, "toTimeString "+tc.zone, got, err, tc.want)
	}

	// Local dates cross into the next day; extended and negative years.
	got, err := vm.callProto(t, "toDateString", NewDate(vm, utcMS(2019, 12, 31, 23, 0, 0, 0)))
	wantStr(t, "toDateString across midnight", got, err, "Wed Jan 01 2020")
	got, err = vm.callProto(t, "toUTCString", NewDate(vm, -62_198_755_200_000))
	wantStr(t, "toUTCString year -1", got, err, "Fri, 01 Jan -0001 00:00:00 GMT")
	got, err = vm.callProto(t, "toISOString", NewDate(vm, MaxTimeMS))
	wantStr(t, "toISOString max", got, err, "+275760-09-13T00:00:00.000Z")

	// Invalid dates.
	invalid := NewDate(vm, math.NaN())
	_, err = vm.callProto(t, "toISOString", invalid)
	wantErr(t, "toISOString invalid", err, "RangeError", "Invalid time value.")
	if got, err := vm.callProto(t, "toJSON", invalid); err != nil || got.Kind != KindNull {
		t.Fatalf("toJSON invalid = (%+v, %v), want null", got, err)
	}
	for _, name := range []string{"toString", "toDateString", "toTimeString", "toUTCString", "toGMTString"} {
		got, err := vm.callProto(t, name, invalid)
		wantStr(t, name+" invalid", got, err, "Invalid Date")
	}

	// Non-Date receivers.
	for _, name := range []string{"toISOString", "toJSON", "toString", "toDateString", "toTimeString", "toUTCString"} {
		_, err := vm.callProto(t, name, StrValue("2020"))
		wantErr(t, name+" receiver", err, "TypeError", "incompatible receiver")
	}
}

// ---------- toLocale*String ----------

func TestLocaleFallback(t *testing.T) {
	cases := []struct {
		t    float64
		kind DateKind
		want string
	}{
		{sampleUTC, DateKindDateTime, "2020-01-15T10:30:45.123Z"},
		{sampleUTC, DateKindDate, "2020-01-15"},
		{sampleUTC, DateKindTime, "10:30:45.123Z"},
		{math.NaN(), DateKindDate, "Invalid Date"},
		{math.Inf(1), DateKindTime, "Invalid Date"},
	}
	for _, tc := range cases {
		if got := LocaleFallback(tc.t, tc.kind); got != tc.want {
			t.Errorf("LocaleFallback(%v, %d) = %q, want %q", tc.t, tc.kind, got, tc.want)
		}
	}
}

func TestToLocaleStringWithoutProvider(t *testing.T) {
	vm := newClockVM(0, twoHoursMS, "EET")
	d := NewDate(vm, sampleUTC)
	want := map[string]string{
		"toLocaleString":     "2020-01-15T10:30:45.123Z",
		"toLocaleDateString": "2020-01-15",
		"toLocaleTimeString": "10:30:45.123Z",
	}
	for name, w := range want {
		// Arguments, even null, are ignored without a provider.
		got, err := vm.callProto(t, name, d, NullValue(), NullValue())
		wantStr(t, name, got, err, w)
		got, err = vm.callProto(t, name, NewDate(vm, math.NaN()))
		wantStr(t, name+" invalid", got, err, "Invalid Date")
		_, err = vm.callProto(t, name, vm.newObject(nil))
		wantErr(t, name+" receiver", err, "TypeError", "Date.prototype."+name)
	}
}

func TestToLocaleStringWithProvider(t *testing.T) {
	vm := newClockVM(0, 0, "UTC")
	vm.locale = &testLocaleProvider{}
	d := NewDate(vm, sampleUTC)

	got, err := vm.callProto(t, "toLocaleString", d)
	wantStr(t, "toLocaleString()", got, err, "locale::2020-01-15T10:30:45.123Z")
	if !vm.lastValidate || vm.locale.lastDate == nil {
		t.Fatal("toLocaleString should validate zones for the built-in locale and pass options")
	}

	options := vm.newObject(map[string]Value{
		"localeMatcher":          StrValue("lookup"),
		"calendar":               StrValue("gregory"),
		"numberingSystem":        StrValue("latn"),
		"hour12":                 NumValue(1),
		"hourCycle":              StrValue("h23"),
		"timeZone":               StrValue("UTC"),
		"weekday":                StrValue("long"),
		"era":                    StrValue("short"),
		"year":                   StrValue("numeric"),
		"month":                  StrValue("2-digit"),
		"day":                    NumValue(2),
		"dayPeriod":              StrValue("narrow"),
		"hour":                   StrValue("numeric"),
		"minute":                 StrValue("2-digit"),
		"second":                 StrValue("2-digit"),
		"fractionalSecondDigits": StrValue("2"),
		"timeZoneName":           StrValue("short"),
		"formatMatcher":          StrValue("basic"),
		"dateStyle":              StrValue("full"),
		"timeStyle":              StrValue("long"),
	})
	vm.customLocale = true
	got, err = vm.callProto(t, "toLocaleDateString", d, vm.newArray(StrValue("de-DE"), StrValue("fr")), options)
	wantStr(t, "toLocaleDateString(de-DE, fr)", got, err, "locale:de-DE,fr:2020-01-15T10:30:45.123Z")
	opts := vm.locale.lastDate
	if vm.lastValidate {
		t.Error("custom locales should not request zone validation")
	}
	checks := []struct {
		name string
		got  *string
		want string
	}{
		{"calendar", opts.Calendar, "gregory"}, {"hourCycle", opts.HourCycle, "h23"},
		{"timeZone", opts.TimeZone, "UTC"}, {"weekday", opts.Weekday, "long"},
		{"era", opts.Era, "short"}, {"year", opts.Year, "numeric"},
		{"month", opts.Month, "2-digit"}, {"day", opts.Day, "2"},
		{"dayPeriod", opts.DayPeriod, "narrow"}, {"hour", opts.Hour, "numeric"},
		{"minute", opts.Minute, "2-digit"}, {"second", opts.Second, "2-digit"},
		{"timeZoneName", opts.TimeZoneName, "short"}, {"dateStyle", opts.DateStyle, "full"},
		{"timeStyle", opts.TimeStyle, "long"},
	}
	for _, c := range checks {
		if c.got == nil || *c.got != c.want {
			t.Errorf("option %s = %v, want %q", c.name, c.got, c.want)
		}
	}
	if opts.Hour12 == nil || !*opts.Hour12 {
		t.Error("hour12 should be read with ToBoolean as true")
	}
	if opts.FractionalSecondDigits == nil || *opts.FractionalSecondDigits != 2 {
		t.Error("fractionalSecondDigits should be read with ToNumber as 2")
	}

	got, err = vm.callProto(t, "toLocaleTimeString", d, StrValue("en-US"), vm.newObject(map[string]Value{"hour12": NumValue(0)}))
	wantStr(t, "toLocaleTimeString(en-US)", got, err, "locale:en-US:2020-01-15T10:30:45.123Z")
	if h := vm.locale.lastDate.Hour12; h == nil || *h {
		t.Error("hour12: 0 should read as false")
	}

	// An invalid date resolves as invalid without reaching the provider.
	calls := vm.locale.dateCalls
	got, err = vm.callProto(t, "toLocaleString", NewDate(vm, math.NaN()))
	wantStr(t, "toLocaleString invalid", got, err, "Invalid Date")
	if vm.locale.dateCalls != calls {
		t.Error("provider called for an invalid date")
	}
}

func TestToLocaleStringErrors(t *testing.T) {
	vm := newClockVM(0, 0, "UTC")
	vm.locale = &testLocaleProvider{}
	d := NewDate(vm, sampleUTC)

	_, err := vm.callProto(t, "toLocaleString", d, NullValue())
	wantErr(t, "null locales", err, "TypeError", "Cannot convert undefined or null to object.")
	_, err = vm.callProto(t, "toLocaleDateString", d, UndefValue(), NullValue())
	wantErr(t, "null options", err, "TypeError", "Cannot convert undefined or null to object.")
	_, err = vm.callProto(t, "toLocaleString", vm.newObject(nil))
	wantErr(t, "incompatible receiver", err, "TypeError", "Date.prototype.toLocaleString")

	_, err = vm.callProto(t, "toLocaleString", d, StrValue("not_a_tag"))
	wantErr(t, "invalid tag", err, "RangeError", "invalid language tag")
	_, err = vm.callProto(t, "toLocaleString", d, UndefValue(), vm.newObject(map[string]Value{"fractionalSecondDigits": NumValue(4)}))
	wantErr(t, "fractionalSecondDigits", err, "RangeError", "fractionalSecondDigits")
	_, err = vm.callProto(t, "toLocaleString", d, UndefValue(), vm.newObject(map[string]Value{
		"hour12": BoolValue(true), "hourCycle": StrValue("bogus"),
	}))
	wantErr(t, "type error from resolution", err, "TypeError", "hourCycle is bogus")
	_, err = vm.callProto(t, "toLocaleString", d, UndefValue(), vm.newObject(map[string]Value{"timeZone": StrValue("Mars/Base")}))
	wantErr(t, "invalid zone", err, "RangeError", "Mars/Base")
	_, err = vm.callProto(t, "toLocaleString", d, UndefValue(), vm.newObject(map[string]Value{"timeZone": StrValue("Fail/Plain")}))
	if err == nil || err.Error() != "plain failure" {
		t.Fatalf("non-locale resolution error = %v, want it passed through", err)
	}
	_, err = vm.callProto(t, "toLocaleString", d, UndefValue(), vm.newObject(map[string]Value{"fractionalSecondDigits": BigValue("2")}))
	wantErr(t, "bigint fractionalSecondDigits", err, "TypeError", "BigInt")
	_, err = vm.callProto(t, "toLocaleString", d, UndefValue(), vm.newObject(map[string]Value{"weekday": SymValue()}))
	wantErr(t, "symbol option", err, "TypeError", "symbol")

	vm.locale.dateErr = errors.New("no locale data")
	_, err = vm.callProto(t, "toLocaleString", d)
	wantErr(t, "provider failure", err, "RangeError", "no locale data")
	vm.locale.dateErr = nil

	finishBefore := vm.finishCalls
	vm.convertErr = vm.TypeError("toString threw")
	_, err = vm.callProto(t, "toLocaleString", d, StrValue("en"))
	wantErr(t, "conversion failure", err, "TypeError", "toString threw")
	if vm.finishCalls != finishBefore+1 {
		t.Fatal("toLocaleString did not finish conversion")
	}

	// Every option read as a string fails the same way on a symbol.
	stringOptions := []string{
		"calendar", "hourCycle", "timeZone", "era", "year", "month", "day", "dayPeriod",
		"hour", "minute", "second", "timeZoneName", "dateStyle", "timeStyle",
	}
	vm.convertErr = nil
	for _, name := range stringOptions {
		_, err := vm.callProto(t, "toLocaleString", d, UndefValue(), vm.newObject(map[string]Value{name: SymValue()}))
		wantErr(t, "symbol "+name, err, "TypeError", "symbol")
	}
}

// ---------- parsing ----------

func TestParseISO(t *testing.T) {
	clock := &fixedClock{offset: twoHoursMS, designation: "EET"}
	cases := []struct {
		in   string
		want float64
	}{
		{"2020", utcMS(2020, 1, 1, 0, 0, 0, 0)},
		{"2020-02", utcMS(2020, 2, 1, 0, 0, 0, 0)},
		{"2020-02-29", utcMS(2020, 2, 29, 0, 0, 0, 0)},
		{"2019-02-29", utcMS(2019, 3, 1, 0, 0, 0, 0)},
		{"2020Z", utcMS(2020, 1, 1, 0, 0, 0, 0)},
		{"2020-01-15T10:30:45.123Z", sampleUTC},
		{"2020-01-15t10:30:45.123z", sampleUTC},
		{"2020-01-15T10:30Z", utcMS(2020, 1, 15, 10, 30, 0, 0)},
		{"2020-01-15T10:30:45Z", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"2020-01-15T10:30:45.1Z", utcMS(2020, 1, 15, 10, 30, 45, 100)},
		{"2020-01-15T10:30:45.12Z", utcMS(2020, 1, 15, 10, 30, 45, 120)},
		{"2020-01-15T10:30:45.123456Z", sampleUTC},
		{"2020-01-15T24:00:00.000Z", utcMS(2020, 1, 16, 0, 0, 0, 0)},
		{"2020-01-15T24:00Z", utcMS(2020, 1, 16, 0, 0, 0, 0)},
		{"2020-01-15T10:30:45+05:30", utcMS(2020, 1, 15, 5, 0, 45, 0)},
		{"2020-01-15T10:30:45-0800", utcMS(2020, 1, 15, 18, 30, 45, 0)},
		{"2020-01-15T12:30:45.123", sampleUTC},
		{"2020-01-15T12:30", utcMS(2020, 1, 15, 10, 30, 0, 0)},
		{"+002020-01-15T10:30:45.123Z", sampleUTC},
		{"+275760-09-13T00:00:00.000Z", MaxTimeMS},
		{"-271821-04-20T00:00:00.000Z", -MaxTimeMS},
		{"-000001-01-01T00:00:00Z", -62_198_755_200_000},
		{"0000-01-01T00:00:00Z", -62_167_219_200_000},
		// Rejected or out of range.
		{"+275760-09-13T00:00:00.001Z", math.NaN()},
		{"-271821-04-19T23:59:59.999Z", math.NaN()},
		{"-000000-01-01T00:00:00Z", math.NaN()},
		{"2020-13-01", math.NaN()},
		{"2020-00-01", math.NaN()},
		{"2020-01-32", math.NaN()},
		{"2020-01-00", math.NaN()},
		{"2020-01-15T25:00Z", math.NaN()},
		{"2020-01-15T10:60Z", math.NaN()},
		{"2020-01-15T10:30:60Z", math.NaN()},
		{"2020-01-15T24:00:01Z", math.NaN()},
		{"2020-01-15T24:00:00.001Z", math.NaN()},
		{"2020-01-15T10:30:45+24:00", math.NaN()},
		{"2020-01-15T10:30:45+05:60", math.NaN()},
		{"2020-01-15T10:30:45+5", math.NaN()},
		{"2020-01-15T10", math.NaN()},
		{"2020-01-15T10:3", math.NaN()},
		{"2020-01-15T10:30:4", math.NaN()},
		{"2020-01-15T10:30:45.Z", math.NaN()},
		{"2020-01-15T10:30:45.123Zjunk", math.NaN()},
		{"+2020-01-15", math.NaN()},
		{"2020-1-15T00:00Z", math.NaN()},
		{"", math.NaN()},
	}
	for _, tc := range cases {
		if got := Parse(tc.in, clock); !sameNumber(got, tc.want) {
			t.Errorf("Parse(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestParseLegacy(t *testing.T) {
	clock := &fixedClock{offset: twoHoursMS, designation: "EET"}
	local := func(year, month, day, hour, minute, sec int) float64 {
		return utcMS(year, month, day, hour, minute, sec, 0) - twoHoursMS
	}
	cases := []struct {
		in   string
		want float64
	}{
		{"Wed, 15 Jan 2020 10:30:45 GMT", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"Wed Jan 15 2020 12:30:45 GMT+0200 (Eastern European Time)", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"Wed Jan 15 2020 05:30:45 UTC-0500", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"Jan 15 2020 05:30:45 -0500", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"Jan 15 2020 15:30:45 +5", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"Jan 15 2020 10:30:45.5 GMT", utcMS(2020, 1, 15, 10, 30, 45, 500)},
		{"Jan 15 2020 10:30:45.123 GMT", utcMS(2020, 1, 15, 10, 30, 45, 123)},
		{"15 Jan 2020 05:30:45 EST", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"15 Jan 2020 06:30:45 EDT", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"15 Jan 2020 04:30:45 CST", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"15 Jan 2020 05:30:45 CDT", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"15 Jan 2020 03:30:45 MST", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"15 Jan 2020 04:30:45 MDT", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"15 Jan 2020 02:30:45 PST", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"15 Jan 2020 03:30:45 PDT", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"15 Jan 2020 10:30:45 Z", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"15 Jan 2020 10:30:45 UT", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"Jan 15 2020", local(2020, 1, 15, 0, 0, 0)},
		{"January 15, 2020", local(2020, 1, 15, 0, 0, 0)},
		{"Sept. 5, 2020", local(2020, 9, 5, 0, 0, 0)},
		{"January 15, 2020 10:30:45 PM", local(2020, 1, 15, 22, 30, 45)},
		{"January 15, 2020 12:00 AM", local(2020, 1, 15, 0, 0, 0)},
		{"January 15, 2020 12:00 PM", local(2020, 1, 15, 12, 0, 0)},
		{"Thursday, 15 January 2020 (a (nested) comment)", local(2020, 1, 15, 0, 0, 0)},
		{"1/15/2020", local(2020, 1, 15, 0, 0, 0)},
		{"1/15/20", local(2020, 1, 15, 0, 0, 0)},
		{"1/15/99", local(1999, 1, 15, 0, 0, 0)},
		{"1/15", local(2001, 1, 15, 0, 0, 0)},
		{"2020/01/15", local(2020, 1, 15, 0, 0, 0)},
		{"2020/01/15 10:30", local(2020, 1, 15, 10, 30, 0)},
		{"2020-1-5", local(2020, 1, 5, 0, 0, 0)},
		{"2020-1-5 10:30:45", local(2020, 1, 5, 10, 30, 45)},
		{"Jan 2020", local(2020, 1, 1, 0, 0, 0)},
		{"2020-01-1", local(2020, 1, 1, 0, 0, 0)},
		{"20-01-15", local(20, 1, 15, 0, 0, 0)},
		{"  Jan 15 2020  ", local(2020, 1, 15, 0, 0, 0)},
		// Rejected.
		{"not a date", math.NaN()},
		{"13:00 PM Jan 1 2020", math.NaN()},
		{"Jan 32 2020", math.NaN()},
		{"Jan Feb 2020", math.NaN()},
		{"Jan 15 2020 10:61", math.NaN()},
		{"Jan 15 2020 10:30:61", math.NaN()},
		{"Jan 15 2020 25:00", math.NaN()},
		{"1/2020", math.NaN()},
		{"2020/01", math.NaN()},
		{"1/", math.NaN()},
		{"1/15/", math.NaN()},
		{"10:", math.NaN()},
		{"Jan 15 2020 10:30:", math.NaN()},
		{"2020-1-", math.NaN()},
		{"2020-1-x", math.NaN()},
		{"Jan 15 2020 +", math.NaN()},
		{"Jan 15 2020 -0500", math.NaN()},
		{"13/15/2020", math.NaN()},
		{"2020", utcMS(2020, 1, 1, 0, 0, 0, 0)},
		{"Jan 15 2020 #", math.NaN()},
		{"Jan 15 2020 1 2", math.NaN()},
		{"15", math.NaN()},
	}
	for _, tc := range cases {
		if got := Parse(tc.in, clock); !sameNumber(got, tc.want) {
			t.Errorf("Parse(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestParseUsesHostClockWithoutProvider(t *testing.T) {
	want := float64(time.Date(2020, 1, 15, 12, 30, 0, 0, time.Local).UnixMilli())
	if got := Parse("2020-01-15T12:30", nil); got != want {
		t.Fatalf("Parse(local, host clock) = %v, want %v", got, want)
	}
}

// ---------- ReadLocaleArgs ----------

func TestReadLocaleArgs(t *testing.T) {
	vm := newTestVM()
	names := []string{"flag", "count", "label"}
	numeric := func(i int) bool { return i == 1 }

	args, err := ReadLocaleArgs(vm, UndefValue(), UndefValue(), names, 0, numeric)
	if err != nil || len(args.Tags) != 0 || len(args.Options) != 0 || vm.readingCalls != 1 {
		t.Fatalf("undefined arguments = (%+v, %v)", args, err)
	}

	args, err = ReadLocaleArgs(vm, StrValue("fr-CA"), NumValue(3), names, 0, numeric)
	if err != nil || len(args.Tags) != 1 || args.Tags[0] != "fr-CA" || len(args.Options) != 0 {
		t.Fatalf("string locale, primitive options = (%+v, %v)", args, err)
	}
	args, err = ReadLocaleArgs(vm, NumValue(5), UndefValue(), names, -1, nil)
	if err != nil || len(args.Tags) != 1 || args.Tags[0] != "5" {
		t.Fatalf("number locale = (%+v, %v)", args, err)
	}

	tagObj := vm.newPrimObject(func(h Hint) (Value, error) {
		if h != HintString {
			t.Errorf("locale tag converted with hint %d, want string", h)
		}
		return StrValue("ja-JP"), nil
	})
	countObj := vm.newPrimObject(func(h Hint) (Value, error) {
		if h != HintNumber {
			t.Errorf("numeric option converted with hint %d, want number", h)
		}
		return NumValue(7), nil
	})
	var order []string
	optionsID := vm.alloc(&testObj{proto: vm.objectProto, getters: map[string]func() Value{
		"flag":  func() Value { order = append(order, "flag"); return StrValue("yes") },
		"count": func() Value { order = append(order, "count"); return countObj },
		"label": func() Value { order = append(order, "label"); return UndefValue() },
	}})
	args, err = ReadLocaleArgs(vm, vm.newArray(StrValue("en-GB"), tagObj), ObjValue(optionsID), names, 0, numeric)
	if err != nil {
		t.Fatalf("array locales: %v", err)
	}
	if strings.Join(args.Tags, ",") != "en-GB,ja-JP" || strings.Join(order, ",") != "flag,count,label" {
		t.Fatalf("tags %v, read order %v", args.Tags, order)
	}
	if len(args.Options) != 2 ||
		args.Options[0] != (OptionEntry{Index: 0, Value: BoolValue(true)}) ||
		args.Options[1] != (OptionEntry{Index: 1, Value: NumValue(7)}) {
		t.Fatalf("options = %+v", args.Options)
	}

	// Array-like locale lists read present indices below a truncated length.
	arrayLike := vm.newObject(map[string]Value{"length": NumValue(3.7), "0": StrValue("de"), "2": StrValue("it")})
	args, err = ReadLocaleArgs(vm, arrayLike, UndefValue(), names, -1, nil)
	if err != nil || strings.Join(args.Tags, ",") != "de,it" {
		t.Fatalf("array-like locales = (%+v, %v)", args, err)
	}
	for _, length := range []Value{NumValue(-1), NumValue(math.NaN()), StrValue("2"), UndefValue(), NumValue(math.Inf(-1))} {
		obj := vm.newObject(map[string]Value{"length": length, "0": StrValue("de")})
		args, err := ReadLocaleArgs(vm, obj, UndefValue(), names, -1, nil)
		if err != nil || len(args.Tags) != 0 {
			t.Errorf("length %+v = (%+v, %v), want no tags", length, args, err)
		}
	}
	for _, length := range []float64{math.Inf(1), MaxArrayLen + 1} {
		_, err := ReadLocaleArgs(vm, vm.newObject(map[string]Value{"length": NumValue(length)}), UndefValue(), names, -1, nil)
		wantErr(t, fmt.Sprintf("length %v", length), err, "RangeError", "Invalid array length")
	}

	// Conversion and string errors propagate.
	vm.convertErr = vm.TypeError("convert failed")
	_, err = ReadLocaleArgs(vm, StrValue("en"), UndefValue(), names, -1, nil)
	wantErr(t, "conversion failure", err, "TypeError", "convert failed")
	vm.convertErr = nil
	_, err = ReadLocaleArgs(vm, SymValue(), UndefValue(), names, -1, nil)
	wantErr(t, "symbol locale", err, "TypeError", "symbol")
}

// ---------- remaining branches ----------

func TestLocaleErrorError(t *testing.T) {
	for _, err := range []*LocaleError{NewRangeError("range message"), NewTypeError("type message"), {}} {
		var e error = err
		if e.Error() != err.Message {
			t.Errorf("Error() = %q, want %q", e.Error(), err.Message)
		}
	}
	if NewRangeError("x").Kind != LocaleRangeError || NewTypeError("x").Kind != LocaleTypeError {
		t.Error("constructors set the wrong kind")
	}
}

func TestEuclideanIntegerDivision(t *testing.T) {
	cases := []struct{ a, b, q, r int64 }{
		{7, 2, 3, 1},
		{-7, 2, -4, 1},
		{7, -2, -3, 1},
		{-7, -2, 4, 1},
		{-6, -2, 3, 0},
		{6, -4, -1, 2},
	}
	for _, tc := range cases {
		if q := divEuclidInt64(tc.a, tc.b); q != tc.q {
			t.Errorf("divEuclidInt64(%d, %d) = %d, want %d", tc.a, tc.b, q, tc.q)
		}
		if r := remEuclidInt64(tc.a, tc.b); r != tc.r {
			t.Errorf("remEuclidInt64(%d, %d) = %d, want %d", tc.a, tc.b, r, tc.r)
		}
	}
}

func TestParseLegacyEdgeCases(t *testing.T) {
	clock := &fixedClock{offset: twoHoursMS, designation: "EET"}
	local := func(year, month, day int) float64 {
		return utcMS(year, month, day, 0, 0, 0, 0) - twoHoursMS
	}
	cases := []struct {
		in   string
		want float64
	}{
		// A zone word followed by a one- or two-digit hour offset.
		{"Jan 15 2020 15:30:45 GMT+5", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"Jan 15 2020 05:30:45 UTC-05", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		// A leading number in 1..12 is the month when no month name is given.
		{"5 15 2020", local(2020, 5, 15)},
		{"12 31 1999", local(1999, 12, 31)},
		// A wide number no greater than 31 after the year is the day.
		{"Jan 2020 015", local(2020, 1, 15)},
		// A digit run too long for int64 saturates and yields an invalid time.
		{"Jan 15 99999999999999999999", math.NaN()},
	}
	for _, tc := range cases {
		if got := Parse(tc.in, clock); !sameNumber(got, tc.want) {
			t.Errorf("Parse(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
	toks, ok := tokenizeLegacy("99999999999999999999")
	if !ok || len(toks) != 1 || toks[0].num != math.MaxInt64 || toks[0].width != 20 {
		t.Errorf("tokenizeLegacy(overflow) = (%+v, %v)", toks, ok)
	}
}
