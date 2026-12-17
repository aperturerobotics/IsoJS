package builtins

import "math"

// Math.sumPrecise is a port of psychoscript's port of JavaScriptCore's small
// xsum accumulator (WTF PreciseSum, after Radford Neal's xsum), so results
// match bit for bit, including the reference host's rounding of a negative
// sum away from zero whenever nothing nonzero lies below the kept bits, which
// WebKit later fixed (8ee560d748ea). Each double is split into chunks of
// 32 mantissa bits indexed by the high bits of its exponent; carries are
// propagated every xCarryTerms additions and once before rounding. Shifts are
// masked to six bits, as Rust's release build wraps them.

const (
	xmBits      = 52
	xeMask      = (1 << 11) - 1
	xmMask      = (1 << xmBits) - 1
	xeBias      = (1 << 10) - 1
	xSign       = math.MinInt64
	xlowExpBits = 5
	xlowExpMask = (1 << xlowExpBits) - 1
	xsChunks    = (1 << (11 - xlowExpBits)) + 3
	xlowMBits   = 1 << xlowExpBits
	xlowMMask   = (1 << xlowMBits) - 1
	xCarryTerms = (1 << (63 - xmBits)) - 1
)

// xsum is the accumulator: the chunks, the additions left before a carry
// pass, the infinity and NaN seen, the count of values and whether any value
// had a clear sign bit.
type xsum struct {
	chunk              [xsChunks]int64
	addsUntilPropagate int64
	inf, nan           int64
	count              int
	hasPos             bool
}

// shl is x << n with n masked to six bits, as Rust's wrapping shift.
func shl(x, n int64) int64 { return x << (uint64(n) & 63) }

// shr is x >> n with n masked to six bits.
func shr(x, n int64) int64 { return x >> (uint64(n) & 63) }

// addInfNaN records an infinity or NaN by its bits: opposite infinities make
// NaN, and the NaN with the largest payload wins.
func (x *xsum) addInfNaN(ivalue int64) {
	mantissa := ivalue & xmMask
	switch {
	case mantissa == 0:
		if x.inf == 0 {
			x.inf = ivalue
		} else if x.inf != ivalue {
			x.inf = int64(math.Float64bits(math.NaN()))
		}
	case x.nan&xmMask <= mantissa:
		x.nan = ivalue &^ xSign
	}
}

// carryPropagate moves each chunk's bits above the low 32 into the next
// chunk and returns the index of the highest nonzero chunk.
func (x *xsum) carryPropagate() int {
	// Find the top nonzero chunk.
	u := int64(xsChunks - 1)
	for 0 <= u && x.chunk[u] == 0 {
		if u == 0 {
			x.addsUntilPropagate = xCarryTerms - 1
			return 0
		}
		u--
	}

	// Carry upward from the bottom, remembering the top nonzero chunk.
	i, uix := int64(0), int64(-1)
	for {
		var cv int64
		for {
			cv = x.chunk[i]
			if cv != 0 {
				break
			}
			i++
			if i > u {
				break
			}
		}
		if i > u {
			break
		}
		chigh := cv >> xlowMBits
		if chigh == 0 {
			uix = i
			i++
			if i > u {
				break
			}
			continue
		}
		if u == i {
			if chigh == -1 {
				uix = i
				break
			}
			u = i + 1
		}
		clow := cv & xlowMMask
		if clow != 0 {
			uix = i
		}
		x.chunk[i] = clow
		if i+1 >= xsChunks {
			x.addInfNaN((xeMask << xmBits) | xmMask)
			u = i
		} else {
			x.chunk[i+1] += chigh
		}
		i++
		if i > u {
			break
		}
	}
	if uix < 0 {
		x.addsUntilPropagate = xCarryTerms - 1
		return 0
	}

	// A top chunk of -1 folds into the one below it.
	for x.chunk[uix] == -1 && uix > 0 {
		x.chunk[uix-1] += -(1 << xlowMBits)
		x.chunk[uix] = 0
		uix--
	}
	x.addsUntilPropagate = xCarryTerms - 1
	return int(uix)
}

// add adds value's mantissa into the two chunks its exponent selects.
func (x *xsum) add(value float64) {
	// Count the value and propagate carries when the chunks may overflow.
	x.count++
	x.hasPos = x.hasPos || !math.Signbit(value)
	if x.addsUntilPropagate == 0 {
		x.carryPropagate()
	}

	// Split the bits: a subnormal has exponent 1 without the hidden bit, an
	// infinity or NaN is recorded apart.
	ivalue := int64(math.Float64bits(value))
	exp := (ivalue >> xmBits) & xeMask
	mantissa := ivalue & xmMask
	high := exp >> xlowExpBits
	low := exp & xlowExpMask
	switch {
	case exp == 0:
		if mantissa == 0 {
			x.addsUntilPropagate--
			return
		}
		low = 1
	case exp == xeMask:
		x.addInfNaN(ivalue)
		x.addsUntilPropagate--
		return
	default:
		mantissa |= 1 << xmBits
	}

	// Add or subtract the mantissa's two parts into their chunks.
	lo := int64(uint64(mantissa)<<uint64(low)) & xlowMMask
	hi := mantissa >> (xlowMBits - low)
	if ivalue < 0 {
		x.chunk[high] -= lo
		x.chunk[high+1] -= hi
	} else {
		x.chunk[high] += lo
		x.chunk[high+1] += hi
	}
	x.addsUntilPropagate--
}

// compute rounds the accumulated sum to a double.
func (x *xsum) compute() float64 {
	// NaN, then an infinity, then the empty sum's -0.
	if x.nan != 0 {
		return math.Float64frombits(uint64(x.nan))
	}
	if x.inf != 0 {
		return math.Float64frombits(uint64(x.inf))
	}
	if x.count == 0 {
		return math.Copysign(0, -1)
	}

	// A sum held in the lowest chunks is exact: zero, or a subnormal.
	i := x.carryPropagate()
	c := x.chunk
	ivalue := c[i]
	if i <= 1 {
		if ivalue == 0 {
			if x.hasPos {
				return 0
			}
			return math.Copysign(0, -1)
		}
		if i == 0 {
			intv := ivalue
			if ivalue < 0 {
				intv = -ivalue
			}
			intv >>= 1
			if ivalue < 0 {
				intv |= xSign
			}
			return math.Float64frombits(uint64(intv))
		}
		intv := ivalue*(1<<(xlowMBits-1)) + c[0]>>1
		if intv < 0 {
			if intv > -(1 << xmBits) {
				return math.Float64frombits(uint64(-intv | xSign))
			}
		} else if uint64(intv) < 1<<xmBits {
			return math.Float64frombits(uint64(intv))
		}
	}

	// Take the top chunk's bits and enough of the next ones for a mantissa
	// with two guard bits.
	intv := int64(math.Float64bits(float64(ivalue)))
	e := (intv >> xmBits) & xeMask
	more := 2 + xmBits + xeBias - e
	ivalue *= shl(1, more)

	// Shift in the chunks below, keeping their remaining bits in lower.
	j := int64(i) - 1
	lower := c[j]
	if more >= xlowMBits {
		more -= xlowMBits
		ivalue += shl(lower, more)
		j--
		if j < 0 {
			lower = 0
		} else {
			lower = c[j]
		}
	}
	ivalue += shr(lower, xlowMBits-more)
	lower &= shl(1, xlowMBits-more) - 1
	nonzeroBelow := func(j int64) bool {
		for j > 0 {
			j--
			if c[j] != 0 {
				return true
			}
		}
		return false
	}

	// Decide the rounding: ties to even for a positive sum; a negative one
	// keeps the reference host's rounding away from zero.
	away := false
	if 0 <= ivalue {
		intv = 0
		switch {
		case ivalue&2 == 0:
		case ivalue&1 != 0 || ivalue&4 != 0:
			away = true
		default:
			if lower == 0 && nonzeroBelow(j) {
				lower = 1
			}
			away = lower != 0
		}
	} else {
		if (-ivalue)&(1<<(xmBits+2)) == 0 {
			pos := shl(1, xlowMBits-1-more)
			ivalue *= 2
			if lower&pos != 0 {
				ivalue++
				lower &^= pos
			}
			e--
		}
		intv = xSign
		ivalue = -ivalue
		if ivalue&3 == 3 {
			away = true
		}
		if lower == 0 && nonzeroBelow(j) {
			lower = 1
		}
		if lower == 0 {
			away = true
		}
	}
	if away {
		ivalue += 4
		if ivalue&(1<<(xmBits+3)) != 0 {
			ivalue >>= 1
			e++
		}
	}

	// Assemble the double, an infinity past the largest exponent.
	ivalue >>= 2
	e += int64(i)<<xlowExpBits - xeBias - xmBits
	if e >= xeMask {
		intv |= xeMask << xmBits
		return math.Float64frombits(uint64(intv))
	}
	intv += e<<xmBits + ivalue&xmMask
	return math.Float64frombits(uint64(intv))
}

// SumPrecise is Math.sumPrecise over values, as psychoscript computes it.
func SumPrecise(values []float64) float64 {
	x := xsum{addsUntilPropagate: xCarryTerms}
	for _, v := range values {
		x.add(v)
	}
	return x.compute()
}
