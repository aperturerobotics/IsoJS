package typed

import (
	"math"
	"testing"

	"github.com/aperturerobotics/isojs/builtins/object"
	runtime "github.com/aperturerobotics/isojs/builtins/rt"
)

func setupVM() *runtime.VM {
	vm := runtime.NewVM()
	object.Setup(vm)
	Setup(vm)
	return vm
}

func TestArrayBufferDataViewAndEndianness(t *testing.T) {
	// Verify ArrayBuffer construction, isView, slice, and DataView big/little-endian access.
	vm := setupVM()
	ab, err := vm.Construct(vm.GetGlobal("ArrayBuffer"), []runtime.Value{runtime.NumValue(8)})
	if err != nil {
		t.Fatalf("new ArrayBuffer(8) failed: %v", err)
	}
	bufID, ok := AsArrayBuffer(vm, ab)
	if !ok || vm.Obj(bufID).BytesData.Len != 8 {
		t.Fatalf("AsArrayBuffer mismatch: ok=%v", ok)
	}

	dv, err := vm.Construct(vm.GetGlobal("DataView"), []runtime.Value{ab, runtime.NumValue(0), runtime.NumValue(8)})
	if err != nil {
		t.Fatalf("new DataView failed: %v", err)
	}
	if _, ok := AsView(vm, dv); !ok {
		t.Fatal("expected DataView to be recognized by AsView")
	}

	setU16, _ := vm.GetProp(dv.Obj, "setUint16")
	getU16, _ := vm.GetProp(dv.Obj, "getUint16")
	if _, err := vm.Call(setU16, dv, []runtime.Value{runtime.NumValue(0), runtime.NumValue(0x1234), runtime.BoolValue(false)}); err != nil {
		t.Fatalf("setUint16 failed: %v", err)
	}
	be, _ := vm.Call(getU16, dv, []runtime.Value{runtime.NumValue(0), runtime.BoolValue(false)})
	le, _ := vm.Call(getU16, dv, []runtime.Value{runtime.NumValue(0), runtime.BoolValue(true)})
	if be.Num != 0x1234 || le.Num != 0x3412 {
		t.Fatalf("endianness mismatch: be=0x%x le=0x%x", int(be.Num), int(le.Num))
	}

	// Verify ArrayBuffer.prototype.slice copies bytes independently.
	sliceFn, _ := vm.GetProp(ab.Obj, "slice")
	sliced, err := vm.Call(sliceFn, ab, []runtime.Value{runtime.NumValue(0), runtime.NumValue(2)})
	if err != nil || vm.Obj(sliced.Obj).BytesData.Len != 2 {
		t.Fatalf("ArrayBuffer.slice failed: %+v, %v", sliced, err)
	}
}

func TestFromBufferTypedArrayMethodsAndClamping(t *testing.T) {
	// Verify FromBuffer alignment validation, Uint8ClampedArray clamping, and TypedArray methods.
	vm := setupVM()
	ab, _ := vm.Construct(vm.GetGlobal("ArrayBuffer"), []runtime.Value{runtime.NumValue(8)})
	if _, err := FromBuffer(vm, runtime.ElemInt32, ab.Obj, runtime.NumValue(2), runtime.UndefValue()); err == nil {
		t.Fatal("expected unaligned offset to return RangeError")
	}
	i32, err := FromBuffer(vm, runtime.ElemInt32, ab.Obj, runtime.NumValue(0), runtime.NumValue(2))
	if err != nil || vm.Obj(i32.Obj).BytesData.Len != 2 {
		t.Fatalf("FromBuffer failed: %+v, %v", i32, err)
	}

	// Verify Uint8ClampedArray.of rounding and clamping.
	clampedCtor := vm.GetGlobal("Uint8ClampedArray")
	ofFn, _ := vm.GetProp(clampedCtor.Obj, "of")
	arr, err := vm.Call(ofFn, clampedCtor, []runtime.Value{runtime.NumValue(-5), runtime.NumValue(2.5), runtime.NumValue(300)})
	if err != nil {
		t.Fatalf("Uint8ClampedArray.of failed: %v", err)
	}
	joinFn, _ := vm.GetProp(arr.Obj, "join")
	joined, _ := vm.Call(joinFn, arr, []runtime.Value{runtime.StrValue(",")})
	if joined.Str != "0,2,255" {
		t.Fatalf("expected '0,2,255', got %q", joined.Str)
	}

	// Verify sort, reverse, subarray, includes, and reduce.
	u16Ctor := vm.GetGlobal("Uint16Array")
	u16Of, _ := vm.GetProp(u16Ctor.Obj, "of")
	u16, _ := vm.Call(u16Of, u16Ctor, []runtime.Value{runtime.NumValue(30), runtime.NumValue(10), runtime.NumValue(20)})
	sortFn, _ := vm.GetProp(u16.Obj, "sort")
	_, _ = vm.Call(sortFn, u16, nil)
	j2, _ := vm.Call(joinFn, u16, []runtime.Value{runtime.StrValue("-")})
	if j2.Str != "10-20-30" {
		t.Fatalf("expected sorted '10-20-30', got %q", j2.Str)
	}

	incFn, _ := vm.GetProp(u16.Obj, "includes")
	if res, _ := vm.Call(incFn, u16, []runtime.Value{runtime.NumValue(20)}); !res.Bool {
		t.Fatal("expected includes(20)=true")
	}

	redFn, _ := vm.GetProp(u16.Obj, "reduce")
	addCb := vm.NewNativeFn("add", 2, func(_ *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
		return runtime.NumValue(args[0].Num + args[1].Num), nil
	}, runtime.UndefValue())
	sum, err := vm.Call(redFn, u16, []runtime.Value{addCb, runtime.NumValue(0)})
	if err != nil || sum.Num != 60 {
		t.Fatalf("expected reduce sum=60, got %+v, %v", sum, err)
	}
}

func TestFromHostZeroCopyReuseAndBoundsCheck(t *testing.T) {
	// Verify FromHost wraps host bytes without copying, reuses existing lends, and rejects out-of-bounds views.
	vm := setupVM()
	hb := &runtime.HostBuffer{Data: []byte{1, 2, 3, 4}}
	first, err := FromHost(vm, &runtime.HostTypedArray{
		Kind:  runtime.ElemUint8,
		Buf:   hb,
		Start: 0,
		Len:   4,
	}, "hostFn")
	if err != nil {
		t.Fatalf("FromHost first call failed: %v", err)
	}
	second, err := FromHost(vm, &runtime.HostTypedArray{
		Kind:  runtime.ElemUint8,
		Buf:   hb,
		Start: 1,
		Len:   2,
	}, "hostFn")
	if err != nil {
		t.Fatalf("FromHost second call failed: %v", err)
	}
	if vm.Obj(first.Obj).BytesData.Store != vm.Obj(second.Obj).BytesData.Store {
		t.Fatal("expected FromHost to reuse storage handle for identical HostBuffer")
	}

	// Out-of-bounds view should return a TypeError.
	if _, err := FromHost(vm, &runtime.HostTypedArray{
		Kind:  runtime.ElemUint8,
		Buf:   hb,
		Start: 2,
		Len:   10,
	}, "hostFn"); err == nil {
		t.Fatal("expected FromHost out-of-bounds view to fail")
	}
}

func TestFloat16ArrayAndDataView(t *testing.T) {
	// Verify Float16Array and DataView getFloat16/setFloat16 across normals, subnormals, zeros, infinities, and NaN.
	vm := setupVM()
	abCtor := vm.GetGlobal("ArrayBuffer")
	dvCtor := vm.GetGlobal("DataView")
	f16Ctor := vm.GetGlobal("Float16Array")

	buf, err := vm.Construct(abCtor, []runtime.Value{runtime.NumValue(16)})
	if err != nil {
		t.Fatalf("ArrayBuffer(16) failed: %v", err)
	}
	dv, err := vm.Construct(dvCtor, []runtime.Value{buf})
	if err != nil {
		t.Fatalf("DataView failed: %v", err)
	}

	setF16, _ := vm.GetProp(dv.Obj, "setFloat16")
	getF16, _ := vm.GetProp(dv.Obj, "getFloat16")
	cases := []struct {
		offset float64
		in     float64
		want   float64
		le     bool
	}{
		{0, 1.5, 1.5, true},
		{2, -3.25, -3.25, false},
		{4, math.Ldexp(1, -24), math.Ldexp(1, -24), true}, // smallest positive subnormal
		{6, 100000, math.Inf(1), true},                    // overflow to +Inf
		{8, math.Inf(-1), math.Inf(-1), false},
		{10, math.Copysign(0, -1), math.Copysign(0, -1), true},
	}
	for _, tc := range cases {
		if _, err := vm.Call(setF16, dv, []runtime.Value{
			runtime.NumValue(tc.offset), runtime.NumValue(tc.in), runtime.BoolValue(tc.le),
		}); err != nil {
			t.Fatalf("setFloat16(%v) failed: %v", tc.in, err)
		}
		got, err := vm.Call(getF16, dv, []runtime.Value{
			runtime.NumValue(tc.offset), runtime.BoolValue(tc.le),
		})
		if err != nil {
			t.Fatalf("getFloat16(%v) failed: %v", tc.offset, err)
		}
		if math.Float64bits(got.Num) != math.Float64bits(tc.want) {
			t.Fatalf("offset %v: got %v (0x%x), want %v (0x%x)",
				tc.offset, got.Num, math.Float64bits(got.Num), tc.want, math.Float64bits(tc.want))
		}
	}

	// NaN round-trip through DataView and Float16Array.of.
	if _, err := vm.Call(setF16, dv, []runtime.Value{
		runtime.NumValue(12), runtime.NumValue(math.NaN()), runtime.BoolValue(true),
	}); err != nil {
		t.Fatalf("setFloat16(NaN) failed: %v", err)
	}
	nanVal, err := vm.Call(getF16, dv, []runtime.Value{runtime.NumValue(12), runtime.BoolValue(true)})
	if err != nil || !math.IsNaN(nanVal.Num) {
		t.Fatalf("expected NaN, got %+v, %v", nanVal, err)
	}

	ofFn, _ := vm.GetProp(f16Ctor.Obj, "of")
	arr, err := vm.Call(ofFn, f16Ctor, []runtime.Value{runtime.NumValue(1.0), runtime.NumValue(2.5), runtime.NumValue(-0.5)})
	if err != nil {
		t.Fatalf("Float16Array.of failed: %v", err)
	}
	atFn, _ := vm.GetProp(arr.Obj, "at")
	v1, err := vm.Call(atFn, arr, []runtime.Value{runtime.NumValue(1)})
	if err != nil || v1.Num != 2.5 {
		t.Fatalf("expected Float16Array.at(1)=2.5, got %+v, %v", v1, err)
	}
}

func TestTypedArrayHugeFiniteIndices(t *testing.T) {
	// Verify that a finite index beyond the int range clamps like an infinite
	// one; converting it to int first gives a platform dependent result.
	vm := setupVM()
	ctor := vm.GetGlobal("Uint8Array")
	ofFn, _ := vm.GetProp(ctor.Obj, "of")
	arr, err := vm.Call(ofFn, ctor, []runtime.Value{runtime.NumValue(3), runtime.NumValue(1), runtime.NumValue(2), runtime.NumValue(1)})
	if err != nil {
		t.Fatalf("Uint8Array.of failed: %v", err)
	}
	method := func(name string) runtime.Value {
		fn, _ := vm.GetProp(arr.Obj, name)
		return fn
	}
	huge, negHuge := runtime.NumValue(1e20), runtime.NumValue(-1e20)

	// Single indices out of range read undefined or throw.
	for _, idx := range []runtime.Value{huge, negHuge} {
		if v, err := vm.Call(method("at"), arr, []runtime.Value{idx}); err != nil || !v.IsUndef() {
			t.Fatalf("at(%v) = %+v, %v; want undefined", idx.Num, v, err)
		}
		if _, err := vm.Call(method("with"), arr, []runtime.Value{idx, runtime.NumValue(0)}); err == nil {
			t.Fatalf("with(%v) should throw a RangeError", idx.Num)
		}
	}

	// lastIndexOf searches everything from a huge start and nothing from a huge
	// negative one.
	for _, c := range []struct {
		from runtime.Value
		want float64
	}{{huge, 3}, {runtime.NumValue(math.Inf(1)), 3}, {negHuge, -1}} {
		v, err := vm.Call(method("lastIndexOf"), arr, []runtime.Value{runtime.NumValue(1), c.from})
		if err != nil || v.Num != c.want {
			t.Fatalf("lastIndexOf(1, %v) = %+v, %v; want %v", c.from.Num, v, err, c.want)
		}
	}
}
