package object

import (
	"math"
	"strings"

	runtime "github.com/aperturerobotics/isojs/builtins/rt"
)

func registerGlobals(vm *runtime.VM) {
	// Register global numeric parsing and classification functions.
	vm.DefineGlobal("parseInt", vm.NewNativeFn("parseInt", 2, GlobalParseInt, runtime.UndefValue()))
	vm.DefineGlobal("parseFloat", vm.NewNativeFn("parseFloat", 1, GlobalParseFloat, runtime.UndefValue()))
	vm.DefineGlobal("isNaN", vm.NewNativeFn("isNaN", 1, globalIsNaN, runtime.UndefValue()))
	vm.DefineGlobal("isFinite", vm.NewNativeFn("isFinite", 1, globalIsFinite, runtime.UndefValue()))
}

// GlobalParseInt implements ECMAScript parseInt(string, radix).
func GlobalParseInt(_ *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Convert the first argument to string and second argument to an int32 radix.
	s, err := runtime.StringOf(runtime.Arg(args, 0))
	if err != nil {
		return runtime.UndefValue(), err
	}
	radixNum, err := runtime.NumberOf(runtime.Arg(args, 1))
	if err != nil {
		return runtime.UndefValue(), err
	}
	radix := int(runtime.ToInt32(radixNum))

	// Strip leading ECMAScript whitespace and optional sign.
	t := strings.TrimLeftFunc(s, runtime.IsJSWhitespace)
	neg := false
	if strings.HasPrefix(t, "-") {
		neg = true
		t = t[1:]
	} else if strings.HasPrefix(t, "+") {
		t = t[1:]
	}

	// Resolve default radix and optional 0x/0X hex prefix.
	if radix == 0 {
		radix = 10
		if strings.HasPrefix(t, "0x") || strings.HasPrefix(t, "0X") {
			radix = 16
			t = t[2:]
		}
	} else if radix == 16 && (strings.HasPrefix(t, "0x") || strings.HasPrefix(t, "0X")) {
		t = t[2:]
	}
	if radix < 2 || radix > 36 {
		return runtime.NumValue(math.NaN()), nil
	}

	// Accumulate valid digits in the resolved base.
	var acc float64
	anyDigit := false
	for i := 0; i < len(t); i++ {
		d := digitValue(t[i])
		if d < 0 || d >= radix {
			break
		}
		acc = acc*float64(radix) + float64(d)
		anyDigit = true
	}
	if !anyDigit {
		return runtime.NumValue(math.NaN()), nil
	}
	if neg {
		return runtime.NumValue(-acc), nil
	}
	return runtime.NumValue(acc), nil
}

func digitValue(b byte) int {
	switch {
	case b >= '0' && b <= '9':
		return int(b - '0')
	case b >= 'a' && b <= 'z':
		return int(b-'a') + 10
	case b >= 'A' && b <= 'Z':
		return int(b-'A') + 10
	default:
		return -1
	}
}

// GlobalParseFloat implements ECMAScript parseFloat(string).
func GlobalParseFloat(_ *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	s, err := runtime.StringOf(runtime.Arg(args, 0))
	if err != nil {
		return runtime.UndefValue(), err
	}
	return runtime.NumValue(runtime.ParseFloatPrefix(s)), nil
}

func globalIsNaN(_ *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	n, err := runtime.NumberOf(runtime.Arg(args, 0))
	if err != nil {
		return runtime.UndefValue(), err
	}
	return runtime.BoolValue(math.IsNaN(n)), nil
}

func globalIsFinite(_ *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	n, err := runtime.NumberOf(runtime.Arg(args, 0))
	if err != nil {
		return runtime.UndefValue(), err
	}
	return runtime.BoolValue(!math.IsNaN(n) && !math.IsInf(n, 0)), nil
}
