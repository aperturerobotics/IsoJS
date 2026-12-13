package std

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"testing"

	"github.com/aperturerobotics/isojs/core"
)

// thrownOf unwraps a thrown host error into its kind and message.
func thrownOf(t *testing.T, err error) (string, string) {
	t.Helper()
	var thrown *core.ThrownError
	if !errors.As(err, &thrown) {
		t.Fatalf("expected a thrown error, got %T %v", err, err)
	}
	if thrown.Value.Kind != core.KindError {
		t.Fatalf("expected an error value, got kind %d", thrown.Value.Kind)
	}
	return thrown.Value.ErrKind, thrown.Value.ErrMsg
}

func TestArgAt(t *testing.T) {
	args := []core.HostValue{core.NumberValue(1), core.StringValue("two")}

	// In range returns a pointer into args.
	if got := argAt(args, 1); got == nil || got.Str != "two" || got != &args[1] {
		t.Fatalf("argAt(1) = %+v", got)
	}

	// Out of range, negative, or no args is nil.
	for _, idx := range []int{-1, 2, 100} {
		if argAt(args, idx) != nil {
			t.Fatalf("argAt(%d) should be nil", idx)
		}
	}
	if argAt(nil, 0) != nil {
		t.Fatal("argAt on nil args should be nil")
	}
}

func TestFieldOf(t *testing.T) {
	obj := core.ObjectValue(
		core.ObjectField{Key: "name", Value: core.StringValue("x")},
		core.ObjectField{Key: "undef", Value: core.Undefined()},
		core.ObjectField{Key: "null", Value: core.Null()},
		core.ObjectField{Key: "zero", Value: core.NumberValue(0)},
		core.ObjectField{Key: "no", Value: core.BoolValue(false)},
		core.ObjectField{Key: "name", Value: core.StringValue("last")},
	)

	// A present field is returned, the last duplicate winning.
	if got := fieldOf(&obj, "name"); got == nil || got.Str != "last" {
		t.Fatalf("fieldOf(name) = %+v", got)
	}

	// Falsy but defined values are still present.
	if got := fieldOf(&obj, "zero"); got == nil || got.Kind != core.KindNumber {
		t.Fatal("zero should be present")
	}
	if got := fieldOf(&obj, "no"); got == nil || got.Kind != core.KindBool {
		t.Fatal("false should be present")
	}

	// Undefined, null and missing fields read as absent.
	for _, key := range []string{"undef", "null", "missing"} {
		if fieldOf(&obj, key) != nil {
			t.Fatalf("fieldOf(%s) should be nil", key)
		}
	}

	// A nil value or a non-object has no fields.
	if fieldOf(nil, "name") != nil {
		t.Fatal("nil value has no fields")
	}
	str := core.StringValue("name")
	if fieldOf(&str, "name") != nil {
		t.Fatal("a string has no fields")
	}
}

func TestTextFrom(t *testing.T) {
	// Only strings are text, including the empty string.
	s := core.StringValue("hi")
	if got, ok := textFrom(&s); !ok || got != "hi" {
		t.Fatalf("textFrom = %q %v", got, ok)
	}
	empty := core.StringValue("")
	if got, ok := textFrom(&empty); !ok || got != "" {
		t.Fatal("empty string is text")
	}
	for _, v := range []core.HostValue{core.NumberValue(1), core.BytesValue([]byte("hi")), core.Null(), core.Undefined()} {
		if _, ok := textFrom(&v); ok {
			t.Fatalf("kind %d is not text", v.Kind)
		}
	}
	if _, ok := textFrom(nil); ok {
		t.Fatal("nil is not text")
	}
}

func TestBytesFrom(t *testing.T) {
	// Bytes are copied, so callers cannot alias the argument.
	b := core.BytesValue([]byte{1, 2, 3})
	got, ok := bytesFrom(&b)
	if !ok || string(got) != "\x01\x02\x03" {
		t.Fatalf("bytesFrom(bytes) = %v %v", got, ok)
	}
	got[0] = 9
	if b.Bytes[0] != 1 {
		t.Fatal("bytesFrom should copy")
	}

	// Strings are their UTF-8 bytes.
	s := core.StringValue("héllo")
	if got, ok := bytesFrom(&s); !ok || string(got) != "héllo" || len(got) != 6 {
		t.Fatalf("bytesFrom(string) = %v %v", got, ok)
	}

	// Empty bytes are still bytes.
	e := core.HostValue{Kind: core.KindBytes}
	if got, ok := bytesFrom(&e); !ok || len(got) != 0 {
		t.Fatal("empty bytes should be bytes")
	}

	// Anything else, or nothing, is not bytes.
	for _, v := range []core.HostValue{core.NumberValue(1), core.ArrayValue(nil), core.Null()} {
		if _, ok := bytesFrom(&v); ok {
			t.Fatalf("kind %d is not bytes", v.Kind)
		}
	}
	if _, ok := bytesFrom(nil); ok {
		t.Fatal("nil is not bytes")
	}
}

func TestNumberFrom(t *testing.T) {
	// Finite numbers, including zero and negatives, are numbers.
	for _, n := range []float64{0, -1.5, 42, math.MaxFloat64, math.SmallestNonzeroFloat64} {
		v := core.NumberValue(n)
		if got, ok := numberFrom(&v); !ok || got != n {
			t.Fatalf("numberFrom(%v) = %v %v", n, got, ok)
		}
	}

	// NaN and infinities are not.
	for _, n := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		v := core.NumberValue(n)
		if got, ok := numberFrom(&v); ok || got != 0 {
			t.Fatalf("numberFrom(%v) should be rejected", n)
		}
	}

	// Other kinds and nil are not numbers, even numeric strings.
	for _, v := range []core.HostValue{core.StringValue("1"), core.BoolValue(true), core.Null()} {
		if _, ok := numberFrom(&v); ok {
			t.Fatalf("kind %d is not a number", v.Kind)
		}
	}
	if _, ok := numberFrom(nil); ok {
		t.Fatal("nil is not a number")
	}
}

func TestFlagFrom(t *testing.T) {
	// Only a true boolean is a set flag.
	yes, no := core.BoolValue(true), core.BoolValue(false)
	if !flagFrom(&yes) || flagFrom(&no) || flagFrom(nil) {
		t.Fatal("flagFrom booleans")
	}
	for _, v := range []core.HostValue{core.NumberValue(1), core.StringValue("true"), core.ObjectValue()} {
		if flagFrom(&v) {
			t.Fatalf("kind %d is not a flag", v.Kind)
		}
	}
}

func TestItemsOf(t *testing.T) {
	// Arrays yield a copy of their items.
	arr := core.ArrayValue([]core.HostValue{core.NumberValue(1), core.StringValue("a")})
	items := itemsOf(&arr)
	if len(items) != 2 || items[1].Str != "a" {
		t.Fatalf("itemsOf = %+v", items)
	}
	items[0] = core.Null()
	if arr.Array[0].Kind != core.KindNumber {
		t.Fatal("itemsOf should copy")
	}

	// Non-arrays and nil yield nothing.
	obj := core.ObjectValue()
	if itemsOf(&obj) != nil || itemsOf(nil) != nil {
		t.Fatal("non-arrays have no items")
	}
	empty := core.ArrayValue(nil)
	if len(itemsOf(&empty)) != 0 {
		t.Fatal("empty array has no items")
	}
}

func TestEntriesOf(t *testing.T) {
	// Objects yield their fields in order.
	obj := core.ObjectValue(fieldPair("b", core.NumberValue(2)), fieldPair("a", core.NumberValue(1)))
	entries := entriesOf(&obj)
	if len(entries) != 2 || entries[0].Key != "b" || entries[1].Value.Number != 1 {
		t.Fatalf("entriesOf = %+v", entries)
	}

	// Non-objects and nil yield nothing.
	arr := core.ArrayValue([]core.HostValue{core.NumberValue(1)})
	if entriesOf(&arr) != nil || entriesOf(nil) != nil {
		t.Fatal("non-objects have no entries")
	}
}

func TestObjectOfAndFieldPair(t *testing.T) {
	// fieldPair builds one field; objectOf keeps fields in order.
	p := fieldPair("k", core.StringValue("v"))
	if p.Key != "k" || p.Value.Str != "v" {
		t.Fatalf("fieldPair = %+v", p)
	}
	obj := objectOf(p, fieldPair("n", core.NumberValue(3)))
	if obj.Kind != core.KindObject || len(obj.Object) != 2 || obj.Object[1].Key != "n" {
		t.Fatalf("objectOf = %+v", obj)
	}
	if v, ok := obj.Field("k"); !ok || v.Str != "v" {
		t.Fatal("objectOf field lookup")
	}

	// No fields is an empty object.
	if empty := objectOf(); empty.Kind != core.KindObject || len(empty.Object) != 0 {
		t.Fatal("objectOf() should be an empty object")
	}
}

func TestThrownAndTypeError(t *testing.T) {
	// thrownError carries its kind and message.
	kind, msg := thrownOf(t, thrownError("RangeError", "too big"))
	if kind != "RangeError" || msg != "too big" {
		t.Fatalf("thrownError = %q %q", kind, msg)
	}

	// typeError is a TypeError.
	kind, msg = thrownOf(t, typeError("expected a string"))
	if kind != "TypeError" || msg != "expected a string" {
		t.Fatalf("typeError = %q %q", kind, msg)
	}
}

func TestIOError(t *testing.T) {
	cases := []struct {
		name string
		err  error
		kind string
	}{
		{"permission", os.ErrPermission, "PermissionDenied"},
		{"wrapped permission", &fs.PathError{Op: "open", Path: "/x", Err: fs.ErrPermission}, "PermissionDenied"},
		{"not exist", os.ErrNotExist, "NotFound"},
		{"wrapped not exist", fmt.Errorf("stat: %w", fs.ErrNotExist), "NotFound"},
		{"other", errors.New("disk on fire"), "Error"},
		{"exists", os.ErrExist, "Error"},
	}

	// Each error class maps to its kind, with the context prefixed to the message.
	for _, tc := range cases {
		kind, msg := thrownOf(t, ioError(tc.err, "fs.read"))
		if kind != tc.kind {
			t.Fatalf("%s: kind %q, want %q", tc.name, kind, tc.kind)
		}
		if want := "fs.read: " + tc.err.Error(); msg != want {
			t.Fatalf("%s: message %q, want %q", tc.name, msg, want)
		}
	}

	// A real missing file is NotFound.
	_, err := os.Open(t.TempDir() + "/missing")
	if kind, _ := thrownOf(t, ioError(err, "open")); kind != "NotFound" {
		t.Fatalf("missing file kind %q", kind)
	}
}

func TestZeroBytes(t *testing.T) {
	// Every byte is cleared in place; empty and nil slices are fine.
	b := []byte("secret")
	zeroBytes(b)
	for i, c := range b {
		if c != 0 {
			t.Fatalf("byte %d not zeroed", i)
		}
	}
	zeroBytes(nil)
	zeroBytes([]byte{})
}
