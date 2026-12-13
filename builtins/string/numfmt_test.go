package strbuiltin

import (
	"math"
	"math/big"
	"math/rand"
	"testing"
)

var radixCases = []struct {
	x     float64
	radix uint32
	want  string
}{
	{math.Float64frombits(0x3fe0000000000000), 2, "0.1"},                                                           // 0.5
	{math.Float64frombits(0x406fe00000000000), 16, "ff"},                                                           // 255
	{math.Float64frombits(0xc06ff00000000000), 16, "-ff.8"},                                                        // -255.5
	{math.Float64frombits(0x3fb999999999999a), 3, "0.0022002200220022002200220022002201"},                          // 0.1
	{math.Float64frombits(0x3fb999999999999a), 2, "0.0001100110011001100110011001100110011001100110011001101"},     // 0.1
	{math.Float64frombits(0x3fd5555555555555), 3, "0.1"},                                                           // 0.3333333333333333
	{math.Float64frombits(0xbfd5555555555555), 3, "-0.1"},                                                          // -0.3333333333333333
	{math.Float64frombits(0x3fe5555555555555), 3, "0.2"},                                                           // 0.6666666666666666
	{math.Float64frombits(0x3fb999999999999a), 36, "0.3lllllllllm"},                                                // 0.1
	{math.Float64frombits(0x405edd2f1a9fbe77), 36, "3f.gez4w97ry"},                                                 // 123.456
	{math.Float64frombits(0xbfe8000000000000), 5, "-0.33333333333333333333334"},                                    // -0.75
	{math.Float64frombits(0x43b0000000000000), 2, "1000000000000000000000000000000000000000000000000000000000000"}, // 1152921504606847000
	{math.Float64frombits(0x7fefffffffffffff), 2, "1111111111111111111111111111111111111111111111111111100000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000"},                                      // 1.7976931348623157e+308
	{math.Float64frombits(0x1), 2, "0.000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000001"}, // 5e-324
	{math.Float64frombits(0x1), 36, "0.0000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000003"}, // 5e-324
	{math.Float64frombits(0x400fffffffffffff), 2, "11.111111111111111111111111111111111111111111111111111"},                                                                                                                                               // 3.9999999999999996
	{math.Float64frombits(0x3ff6666666666666), 5, "1.2"},                                                     // 1.4
	{math.Float64frombits(0x4004000000000000), 9, "2.44444444444444444"},                                     // 2.5
	{math.Float64frombits(0xbe7ad7f29abcaf48), 35, "-0.000058swiucan8g"},                                     // -1e-7
	{math.Float64frombits(0x40c81cd6e631f8a1), 11, "9303.75168584347"},                                       // 12345.6789
	{math.Float64frombits(0x4011666666666666), 17, "4.5g295g295g29"},                                         // 4.35
	{math.Float64frombits(0x4058ff5c28f5c28f), 33, "30.wm3kq2a7j"},                                           // 99.99
	{math.Float64frombits(0x3fefffffffffffff), 2, "0.11111111111111111111111111111111111111111111111111111"}, // 0.9999999999999999
	{math.Float64frombits(0x4340000000000000), 2, "100000000000000000000000000000000000000000000000000000"},  // 9007199254740992
	{math.Float64frombits(0x4330000000000000), 3, "210212120220220211102011121012021"},                       // 4503599627370496
}

var fixedCases = []struct {
	x      float64
	digits int
	want   string
}{
	{math.Float64frombits(0x0), 0, "0"},                                       // 0
	{math.Float64frombits(0x3fe0000000000000), 0, "1"},                        // 0.5
	{math.Float64frombits(0x3ff8000000000000), 0, "2"},                        // 1.5
	{math.Float64frombits(0x4004000000000000), 0, "3"},                        // 2.5
	{math.Float64frombits(0x3ff0147ae147ae14), 2, "1.00"},                     // 1.005
	{math.Float64frombits(0x3ff7333333333333), 1, "1.4"},                      // 1.45
	{math.Float64frombits(0x3eb0c6f7a0b5ed8d), 7, "0.0000010"},                // 0.000001
	{math.Float64frombits(0x405edd2f1a9fbe77), 10, "123.4560000000"},          // 123.456
	{math.Float64frombits(0x4415af1d78b58c40), 2, "100000000000000000000.00"}, // 100000000000000000000
	{math.Float64frombits(0x4058ffae147ae148), 2, "100.00"},                   // 99.995
	{math.Float64frombits(0x4023fd70a3d70a3d), 2, "9.99"},                     // 9.995
	{math.Float64frombits(0x3fa999999999999a), 1, "0.1"},                      // 0.05
	{math.Float64frombits(0x408f3fffcb923a2a), 3, "1000.000"},                 // 999.9999
	{math.Float64frombits(0x3de0e7ad82221eec), 20, "0.00000000012300000000"},  // 1.23e-10
	{math.Float64frombits(0x1), 100, "0.0000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000"},                // 5e-324
	{math.Float64frombits(0x3fb999999999999a), 100, "0.1000000000000000055511151231257827021181583404541015625000000000000000000000000000000000000000000000"}, // 0.1
}

var f16Cases = []struct{ x, want float64 }{
	{math.Float64frombits(0x3ff0000000000000), math.Float64frombits(0x3ff0000000000000)}, // 1 -> 1
	{math.Float64frombits(0x3ff5645a1cac0831), math.Float64frombits(0x3ff5640000000000)}, // 1.337 -> 1.3369140625
	{math.Float64frombits(0x40effc0000000000), math.Float64frombits(0x40effc0000000000)}, // 65504 -> 65504
	{math.Float64frombits(0x40effdffae147ae1), math.Float64frombits(0x40effc0000000000)}, // 65519.99 -> 65504
	{math.Float64frombits(0x40effe0000000000), math.Inf(1)},                              // 65520 -> Infinity
	{math.Float64frombits(0x40f86a0000000000), math.Inf(1)},                              // 100000 -> Infinity
	{math.Float64frombits(0xc0f86a0000000000), math.Inf(-1)},                             // -100000 -> -Infinity
	{math.Float64frombits(0x3e70000000000000), math.Float64frombits(0x3e70000000000000)}, // 5.960464477539063e-8 -> 5.960464477539063e-8
	{math.Float64frombits(0x3e60000000000000), math.Float64frombits(0x0)},                // 2.9802322387695312e-8 -> 0
	{math.Float64frombits(0x3e60000000000000), math.Float64frombits(0x0)},                // 2.9802322387695312e-8 -> 0
	{math.Float64frombits(0x3e78000000000000), math.Float64frombits(0x3e80000000000000)}, // 8.940696716308594e-8 -> 1.1920928955078125e-7
	{math.Float64frombits(0x3e80000000000000), math.Float64frombits(0x3e80000000000000)}, // 1.1920928955078125e-7 -> 1.1920928955078125e-7
	{math.Float64frombits(0x3f0ff80000000000), math.Float64frombits(0x3f0ff80000000000)}, // 0.00006097555160522461 -> 0.00006097555160522461
	{math.Float64frombits(0x3f10000000000000), math.Float64frombits(0x3f10000000000000)}, // 0.00006103515625 -> 0.00006103515625
	{math.Float64frombits(0x3ff0020000000000), math.Float64frombits(0x3ff0000000000000)}, // 1.00048828125 -> 1
	{math.Float64frombits(0x3ff0060000000000), math.Float64frombits(0x3ff0080000000000)}, // 1.00146484375 -> 1.001953125
	{math.Float64frombits(0x3ff0040000000000), math.Float64frombits(0x3ff0040000000000)}, // 1.0009765625 -> 1.0009765625
	{math.Float64frombits(0x3fb999999999999a), math.Float64frombits(0x3fb9980000000000)}, // 0.1 -> 0.0999755859375
	{math.Float64frombits(0xbfb999999999999a), math.Float64frombits(0xbfb9980000000000)}, // -0.1 -> -0.0999755859375
	{math.Float64frombits(0x3ddb7cdfd9d7bdbb), math.Float64frombits(0x0)},                // 1e-10 -> 0
	{math.Float64frombits(0xbddb7cdfd9d7bdbb), math.Copysign(0, -1)},                     // -1e-10 -> 0
	{math.Float64frombits(0x3e601b2b29a4692b), math.Float64frombits(0x3e70000000000000)}, // 3e-8 -> 5.960464477539063e-8
	{math.Float64frombits(0x40a0020000000000), math.Float64frombits(0x40a0000000000000)}, // 2049 -> 2048
	{math.Float64frombits(0x40a0060000000000), math.Float64frombits(0x40a0080000000000)}, // 2051 -> 2052
	{math.Float64frombits(0x40affe0000000000), math.Float64frombits(0x40b0000000000000)}, // 4095 -> 4096
	{math.Float64frombits(0x3eef75104d551d69), math.Float64frombits(0x3eef800000000000)}, // 0.000015 -> 0.000015020370483398438
	{math.Float64frombits(0xc0effe0000000000), math.Inf(-1)},                             // -65520 -> -Infinity
	{math.Float64frombits(0x3fd55553ef6b5d46), math.Float64frombits(0x3fd5540000000000)}, // 0.333333 -> 0.333251953125
}

var sumPreciseCases = []struct {
	in   []float64
	want float64
}{
	{[]float64{math.Float64frombits(0xbff0000000000000)}, math.Float64frombits(0xbff0000000000000)},                                                                                     // -1
	{[]float64{math.Float64frombits(0xbfe0000000000000)}, math.Float64frombits(0xbfe0000000000000)},                                                                                     // -0.5
	{[]float64{math.Float64frombits(0xc004000000000000)}, math.Float64frombits(0xc004000000000000)},                                                                                     // -2.5
	{[]float64{math.Float64frombits(0xbff0000000000000), math.Float64frombits(0xbca0000000000000)}, math.Float64frombits(0xbff0000000000000)},                                           // -1
	{[]float64{math.Float64frombits(0xbff0000000000001), math.Float64frombits(0xbca0000000000000)}, math.Float64frombits(0xbff0000000000002)},                                           // -1.0000000000000004
	{[]float64{math.Float64frombits(0xbff0000000000000), math.Float64frombits(0xbca0000000000000), math.Float64frombits(0xbc30000000000000)}, math.Float64frombits(0xbff0000000000001)}, // -1.0000000000000002
	{[]float64{math.Float64frombits(0xbff0000000000000), math.Float64frombits(0xbca0000000000000), math.Float64frombits(0xb370000000000000)}, math.Float64frombits(0xbff0000000000001)}, // -1.0000000000000002
	{[]float64{math.Float64frombits(0xbff0000000000001), math.Float64frombits(0xbca0000000000000), math.Float64frombits(0x3c30000000000000)}, math.Float64frombits(0xbff0000000000001)}, // -1.0000000000000002
	{[]float64{math.Float64frombits(0xbff0000000000001), math.Float64frombits(0xbca0000000000000), math.Float64frombits(0x3370000000000000)}, math.Float64frombits(0xbff0000000000001)}, // -1.0000000000000002
	{[]float64{math.Float64frombits(0x3ff0000000000000), math.Float64frombits(0x3ca0000000000000)}, math.Float64frombits(0x3ff0000000000000)},                                           // 1
	{[]float64{math.Float64frombits(0x3ff0000000000001), math.Float64frombits(0x3ca0000000000000)}, math.Float64frombits(0x3ff0000000000002)},                                           // 1.0000000000000004
	{[]float64{math.Float64frombits(0x3ff0000000000000), math.Float64frombits(0x3ca0000000000000), math.Float64frombits(0x3370000000000000)}, math.Float64frombits(0x3ff0000000000001)}, // 1.0000000000000002
	{[]float64{math.Float64frombits(0x3ff0000000000001), math.Float64frombits(0x3ca0000000000000), math.Float64frombits(0xb370000000000000)}, math.Float64frombits(0x3ff0000000000001)}, // 1.0000000000000002
	{[]float64{math.Float64frombits(0x8000000000000001)}, math.Float64frombits(0x8000000000000001)},                                                                                     // -5e-324
	{[]float64{math.Float64frombits(0x8000000000000001), math.Float64frombits(0x8000000000000001)}, math.Float64frombits(0x8000000000000002)},                                           // -1e-323
	{[]float64{math.Float64frombits(0x8010000000000000), math.Float64frombits(0x1)}, math.Float64frombits(0x800fffffffffffff)},                                                          // -2.225073858507201e-308
	{[]float64{math.Float64frombits(0xffefffffffffffff), math.Float64frombits(0xffefffffffffffff)}, math.Inf(-1)},                                                                       // -Infinity
	{[]float64{math.Float64frombits(0xffefffffffffffff), math.Float64frombits(0xfc90000000000000)}, math.Inf(-1)},                                                                       // -Infinity
	{[]float64{math.Float64frombits(0xffefffffffffffff), math.Float64frombits(0xfc80000000000000)}, math.Float64frombits(0xffefffffffffffff)},                                           // -1.7976931348623157e+308
	{[]float64{math.Float64frombits(0x7fefffffffffffff), math.Float64frombits(0x7c80000000000000)}, math.Float64frombits(0x7fefffffffffffff)},                                           // 1.7976931348623157e+308
	{[]float64{math.Float64frombits(0x7fefffffffffffff), math.Float64frombits(0x7c90000000000000)}, math.Inf(1)},                                                                        // Infinity
	{[]float64{math.Float64frombits(0xffe1ccf385ebc8a0), math.Float64frombits(0xffe1ccf385ebc8a0), math.Float64frombits(0x7fe1ccf385ebc8a0)}, math.Float64frombits(0xffe1ccf385ebc8a0)}, // -1e+308
	{[]float64{math.Float64frombits(0x46293e5939a08cea), math.Float64frombits(0xc6293e5939a08cea), math.Float64frombits(0xbff0000000000000)}, math.Float64frombits(0xbff0000000000000)}, // -1
	{[]float64{math.Float64frombits(0x46293e5939a08cea), math.Float64frombits(0xbff0000000000000), math.Float64frombits(0xc6293e5939a08cea)}, math.Float64frombits(0xbff0000000000000)}, // -1
	{[]float64{math.Float64frombits(0xc341c37937e08000), math.Float64frombits(0x3ff0000000000000), math.Float64frombits(0x3ff0000000000000)}, math.Float64frombits(0xc341c37937e07fff)}, // -9999999999999998
	{[]float64{math.Float64frombits(0xc340000000000000), math.Float64frombits(0xbff0000000000000)}, math.Float64frombits(0xc340000000000000)},                                           // -9007199254740992
	{[]float64{math.Float64frombits(0xc340000000000000), math.Float64frombits(0xc008000000000000)}, math.Float64frombits(0xc340000000000002)},                                           // -9007199254740996
	{[]float64{math.Float64frombits(0xc340000000000000), math.Float64frombits(0xbff0000000000000), math.Float64frombits(0xb9b0000000000000)}, math.Float64frombits(0xc340000000000001)}, // -9007199254740994
	{[]float64{math.Float64frombits(0x4008000000000000), math.Float64frombits(0xd4b249ad2594c37d), math.Float64frombits(0x54b249ad2594c37d)}, math.Float64frombits(0x4008000000000000)}, // 3
	{[]float64{math.Float64frombits(0xbfb999999999999a), math.Float64frombits(0xbfc999999999999a), math.Float64frombits(0xbfd3333333333333)}, math.Float64frombits(0xbfe3333333333333)}, // -0.6
	{[]float64{math.Inf(1), math.Inf(-1), math.NaN()}, math.NaN()},                                                                                                                      // NaN
	{[]float64{math.Inf(-1), math.Float64frombits(0xffe1ccf385ebc8a0)}, math.Inf(-1)},                                                                                                   // -Infinity
	{[]float64{math.Inf(-1), math.Inf(-1)}, math.Inf(-1)},                                                                                                                               // -Infinity
	{[]float64{math.Float64frombits(0x1), math.Float64frombits(0x8000000000000002)}, math.Float64frombits(0x8000000000000001)},                                                          // -5e-324
	{[]float64{math.Float64frombits(0xffe0000000000000), math.Float64frombits(0xffe0000000000000)}, math.Inf(-1)},                                                                       // -Infinity
	{[]float64{math.Float64frombits(0x7fe0000000000000), math.Float64frombits(0x7fe0000000000000), math.Float64frombits(0xffe0000000000000)}, math.Float64frombits(0x7fe0000000000000)}, // 8.98846567431158e+307
	{[]float64{math.Copysign(0, -1), math.Copysign(0, -1), math.Float64frombits(0x0)}, math.Float64frombits(0x0)},                                                                       // 0
	{[]float64{math.Copysign(0, -1), math.Copysign(0, -1)}, math.Copysign(0, -1)},                                                                                                       // 0
	{[]float64{math.Float64frombits(0xbff0000000000000), math.Float64frombits(0x3ff0000000000000)}, math.Float64frombits(0x0)},                                                          // 0
}

func TestToRadixCases(t *testing.T) {
	for _, c := range radixCases {
		if got := toRadix(c.x, c.radix); got != c.want {
			t.Errorf("toRadix(%v, %d) = %q, want %q", c.x, c.radix, got, c.want)
		}
	}
	special := []struct {
		x    float64
		want string
	}{{nan, "NaN"}, {posInf, "Infinity"}, {negInf, "-Infinity"}, {0, "0"}, {negZero, "0"}}
	for _, c := range special {
		if got := toRadix(c.x, 7); got != c.want {
			t.Errorf("toRadix(%v, 7) = %q, want %q", c.x, got, c.want)
		}
	}
}

// parseRadix returns the double nearest the digits s in radix.
func parseRadix(t *testing.T, s string, radix uint32) float64 {
	t.Helper()
	neg := s != "" && s[0] == '-'
	if neg {
		s = s[1:]
	}
	v := new(big.Rat)
	scale := big.NewRat(1, 1)
	r := new(big.Rat).SetInt64(int64(radix))
	frac := false

	for i := 0; i < len(s); i++ {
		if s[i] == '.' {
			frac = true
			continue
		}
		d := new(big.Rat).SetInt64(int64(digitValue(s[i])))
		if d.Cmp(r) >= 0 {
			t.Fatalf("digit %q out of radix %d", s[i], radix)
		}
		if frac {
			scale.Quo(scale, r)
			v.Add(v, d.Mul(d, scale))
		} else {
			v.Mul(v, r).Add(v, d)
		}
	}
	f, _ := v.Float64()
	if neg {
		f = -f
	}
	return f
}

func TestToRadixRoundTrip(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	values := []float64{0.1, 0.3, 0.5, 1.5, 7.5, 0.999999999999, 1 - math.Ldexp(1, -53), 1e21, 1.152921504606848e18,
		math.MaxFloat64, math.SmallestNonzeroFloat64, 3.602879701896397e16, 123.456, 1.4, 4.35, 2.5, 0.75}
	for range 300 {
		values = append(values, math.Ldexp(rng.Float64(), rng.Intn(140)-70))
	}
	for _, x := range values {
		for radix := uint32(2); radix <= 36; radix++ {
			for _, v := range []float64{x, -x} {
				s := toRadix(v, radix)
				if got := parseRadix(t, s, radix); got != v {
					t.Fatalf("toRadix(%v, %d) = %q reads back as %v", v, radix, s, got)
				}
			}
		}
	}
	// Integers print exactly, even beyond 2^53.
	for _, x := range []float64{1e21, 3.602879701896397e16, math.MaxFloat64, math.Ldexp(3, 80)} {
		b, _ := new(big.Float).SetFloat64(x).Int(nil)
		for _, radix := range []uint32{2, 3, 7, 10, 16, 36} {
			if got, want := toRadix(x, radix), b.Text(int(radix)); got != want {
				t.Errorf("toRadix(%v, %d) = %q, want %q", x, radix, got, want)
			}
		}
	}
}

func TestNumToFixedCases(t *testing.T) {
	for _, c := range fixedCases {
		if got := numToFixed(c.x, c.digits); got != c.want {
			t.Errorf("numToFixed(%v, %d) = %q, want %q", c.x, c.digits, got, c.want)
		}
	}
	if got := numToFixed(nan, 2); got != "NaN" {
		t.Errorf("numToFixed(NaN) = %q", got)
	}
}

func TestF16RoundCases(t *testing.T) {
	for _, c := range f16Cases {
		if got := f16Round(c.x); !sameValue(got, c.want) {
			t.Errorf("f16Round(%v) = %v, want %v", c.x, got, c.want)
		}
	}
	for _, x := range []float64{nan, posInf, negInf, 0, negZero} {
		if got := f16Round(x); !sameValue(got, x) {
			t.Errorf("f16Round(%v) = %v", x, got)
		}
	}
	// Every binary16 value round-trips, and midpoints between neighbours round to the even one.
	prev := 0.0
	for bits := uint16(1); bits < 0x7c00; bits++ {
		v := f16Value(bits)
		if got := f16Round(v); got != v {
			t.Fatalf("f16Round(%v) = %v", v, got)
		}
		if got := f16Round(-v); got != -v {
			t.Fatalf("f16Round(%v) = %v", -v, got)
		}
		mid := (prev + v) / 2
		want := v
		if bits&1 == 1 {
			want = prev
		}
		if got := f16Round(mid); !sameValue(got, want) {
			t.Fatalf("f16Round(midpoint %v) = %v, want %v", mid, got, want)
		}
		prev = v
	}
}

// f16Value decodes a positive finite binary16 bit pattern.
func f16Value(bits uint16) float64 {
	exp := int(bits >> 10)
	frac := float64(bits & 0x3ff)
	if exp == 0 {
		return math.Ldexp(frac, -24)
	}
	return math.Ldexp(1024+frac, exp-25)
}

// exactSum is Math.sumPrecise computed with big floats: the exact sum rounded once, ties to even.
func exactSum(xs []float64) float64 {
	posInfs, negInfs, allNegZero := false, false, true
	acc := new(big.Float).SetPrec(4096).SetMode(big.ToNearestEven)
	for _, x := range xs {
		switch {
		case math.IsNaN(x):
			return math.NaN()
		case math.IsInf(x, 1):
			posInfs = true
		case math.IsInf(x, -1):
			negInfs = true
		default:
			if !(x == 0 && math.Signbit(x)) {
				allNegZero = false
			}
			acc.Add(acc, new(big.Float).SetFloat64(x))
		}
	}
	switch {
	case posInfs && negInfs:
		return math.NaN()
	case posInfs:
		return math.Inf(1)
	case negInfs:
		return math.Inf(-1)
	case acc.Sign() == 0 && allNegZero:
		return math.Copysign(0, -1)
	case acc.Sign() == 0:
		return 0
	}
	f, _ := acc.Float64()
	return f
}

func TestSumPreciseCases(t *testing.T) {
	for _, c := range sumPreciseCases {
		if got := sumPrecise(c.in); !sameValue(got, c.want) {
			t.Errorf("sumPrecise(%v) = %v (%#x), want %v (%#x)", c.in, got, math.Float64bits(got), c.want,
				math.Float64bits(c.want))
		}
		if ref := exactSum(c.in); !sameValue(ref, c.want) {
			t.Errorf("exactSum of %v = %v, want %v", c.in, ref, c.want)
		}
	}
}

func TestSumPreciseRounding(t *testing.T) {
	ulp := func(e int) float64 { return math.Ldexp(1, e) }
	one, oneUp := 1.0, math.Nextafter(1, 2) // even and odd last bit
	for _, sign := range []float64{1, -1} {
		cases := []struct {
			in   []float64
			want float64
		}{
			{[]float64{one}, one},
			{[]float64{0.5}, 0.5},
			{[]float64{2.5}, 2.5},
			// Exact ties round to the even neighbour.
			{[]float64{one, ulp(-53)}, one},
			{[]float64{oneUp, ulp(-53)}, math.Nextafter(oneUp, 2)},
			// A sticky bit just below the guard bit, or far below it, breaks the tie away from zero.
			{[]float64{one, ulp(-53), ulp(-60)}, oneUp},
			{[]float64{one, ulp(-53), ulp(-200)}, oneUp},
			{[]float64{one, ulp(-53), ulp(-1074)}, oneUp},
			// A sticky bit against the sign breaks the tie toward zero.
			{[]float64{oneUp, ulp(-53), -ulp(-60)}, oneUp},
			{[]float64{oneUp, ulp(-53), -ulp(-200)}, oneUp},
			{[]float64{one, ulp(-53), -ulp(-1074)}, one},
			// Above and below half an ulp.
			{[]float64{one, ulp(-53), ulp(-54)}, oneUp},
			{[]float64{one, ulp(-54), ulp(-55)}, one},
			{[]float64{one, -ulp(-54)}, one},
			{[]float64{one, -ulp(-54), -ulp(-90)}, math.Nextafter(1, 0)},
			{[]float64{oneUp, -ulp(-53)}, math.Nextafter(oneUp, 2) - ulp(-51)},
			// Subnormals.
			{[]float64{ulp(-1074)}, ulp(-1074)},
			{[]float64{ulp(-1074), ulp(-1074), ulp(-1074)}, 3 * ulp(-1074)},
			{[]float64{math.SmallestNonzeroFloat64 * 7, ulp(-1022)}, ulp(-1022) + 7*ulp(-1074)},
			{[]float64{ulp(-1022), -ulp(-1074)}, ulp(-1022) - ulp(-1074)},
			{[]float64{ulp(-1000), -ulp(-1000), ulp(-1074)}, ulp(-1074)},
			// Overflow and the largest finite sums.
			{[]float64{math.MaxFloat64, ulp(970)}, math.Inf(1)},
			{[]float64{math.MaxFloat64, ulp(969)}, math.MaxFloat64},
			{[]float64{math.MaxFloat64, ulp(969), ulp(969)}, math.Inf(1)},
			{[]float64{math.MaxFloat64, ulp(970), -ulp(-1074)}, math.MaxFloat64},
			{[]float64{math.MaxFloat64, math.MaxFloat64, -math.MaxFloat64}, math.MaxFloat64},
			// Catastrophic cancellation.
			{[]float64{1e308, 1, -1e308}, 1},
			{[]float64{ulp(1023), ulp(-1074), -ulp(1023)}, ulp(-1074)},
			{[]float64{1e30, 0.1, -1e30, -0.1}, 0},
			{[]float64{ulp(60), 3, -ulp(60), -1}, 2},
		}
		for _, c := range cases {
			in := make([]float64, len(c.in))
			for i, x := range c.in {
				in[i] = sign * x
			}
			want := sign * c.want
			if c.want == 0 {
				want = 0
			}
			if got := sumPrecise(in); !sameValue(got, want) {
				t.Errorf("sumPrecise(%v) = %v (%#x), want %v (%#x)", in, got, math.Float64bits(got), want,
					math.Float64bits(want))
			}
			if ref := exactSum(in); !sameValue(ref, want) {
				t.Errorf("exactSum of %v = %v, want %v", in, ref, want)
			}
		}
	}
}

func TestSumPreciseSpecialValues(t *testing.T) {
	cases := []struct {
		in   []float64
		want float64
	}{
		{nil, negZero},
		{[]float64{negZero}, negZero},
		{[]float64{0}, 0},
		{[]float64{1, -1}, 0},
		{[]float64{-1, 1}, 0},
		{[]float64{negZero, 1, -1}, 0},
		{[]float64{nan}, nan},
		{[]float64{1, nan, posInf}, nan},
		{[]float64{posInf, posInf}, posInf},
		{[]float64{negInf, negInf, 1e308}, negInf},
		{[]float64{negInf, posInf}, nan},
		{[]float64{posInf, nan}, nan},
		{[]float64{math.MaxFloat64, math.MaxFloat64, negInf}, negInf},
	}
	for _, c := range cases {
		if got := sumPrecise(c.in); !sameValue(got, c.want) {
			t.Errorf("sumPrecise(%v) = %v, want %v", c.in, got, c.want)
		}
	}
	// The NaN payload survives.
	payload := math.Float64frombits(0x7ff8000000000123)
	if got := sumPrecise([]float64{1, payload}); math.Float64bits(got) != 0x7ff8000000000123 {
		t.Errorf("NaN payload = %#x", math.Float64bits(got))
	}
}

func TestSumPreciseManyTerms(t *testing.T) {
	repeat := func(n int, xs ...float64) []float64 {
		var out []float64
		for range n {
			out = append(out, xs...)
		}
		return out
	}
	cases := []struct {
		in   []float64
		want float64
	}{
		{repeat(5000, 0.1), exactSum(repeat(5000, 0.1))},
		{repeat(5000, -0.1), exactSum(repeat(5000, -0.1))},
		{repeat(3000, math.MaxFloat64, -math.MaxFloat64), 0},
		{append(repeat(4100, math.MaxFloat64), repeat(4099, -math.MaxFloat64)...), math.MaxFloat64},
		{append(repeat(4100, -math.MaxFloat64), repeat(4099, math.MaxFloat64)...), -math.MaxFloat64},
		{append(repeat(4100, math.MaxFloat64), repeat(4100, -math.MaxFloat64)...), 0},
		{repeat(4100, math.MaxFloat64), posInf},
		{repeat(4100, -math.MaxFloat64), negInf},
		{repeat(4097, 1, -0.5, ulp53()), exactSum(repeat(4097, 1, -0.5, ulp53()))},
		{repeat(2100, math.SmallestNonzeroFloat64), 2100 * math.SmallestNonzeroFloat64},
		{append(repeat(2100, -1.0), repeat(2100, math.Ldexp(1, -53))...), exactSum(append(repeat(2100, -1.0), repeat(2100, math.Ldexp(1, -53))...))},
	}
	for i, c := range cases {
		if got := sumPrecise(c.in); !sameValue(got, c.want) {
			t.Errorf("case %d: sumPrecise of %d terms = %v, want %v", i, len(c.in), got, c.want)
		}
	}
}

func ulp53() float64 { return math.Ldexp(1, -53) }

func TestSumPreciseRandom(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	gen := func() float64 {
		switch rng.Intn(6) {
		case 0:
			return math.Float64frombits(rng.Uint64() &^ (0x7ff << 52)) // subnormal or zero
		case 1:
			return float64(rng.Intn(2001)-1000) * math.Ldexp(1, rng.Intn(120)-60)
		case 2:
			return math.Ldexp(rng.Float64()-0.5, rng.Intn(2098)-1074)
		case 3:
			return (rng.Float64() - 0.5) * 1e16
		default:
			f := math.Float64frombits(rng.Uint64())
			if math.IsNaN(f) || math.IsInf(f, 0) {
				return 1
			}
			return f
		}
	}
	for range 3000 {
		n := 1 + rng.Intn(8)
		xs := make([]float64, n)
		for i := range xs {
			xs[i] = gen()
		}
		// Build near-ties by adding a value and nearly cancelling it.
		if rng.Intn(3) == 0 {
			s := exactSum(xs)
			if !math.IsInf(s, 0) && s != 0 {
				e := math.Ilogb(s) - 53
				xs = append(xs, math.Ldexp(float64(rng.Intn(5)-2), e))
				if rng.Intn(2) == 0 {
					xs = append(xs, math.Ldexp(float64(rng.Intn(3)-1), e-rng.Intn(80)))
				}
			}
		}
		want := exactSum(xs)
		if got := sumPrecise(xs); !sameValue(got, want) {
			t.Fatalf("sumPrecise(%v) = %v (%#x), want %v (%#x)", xs, got, math.Float64bits(got), want,
				math.Float64bits(want))
		}
	}
}
