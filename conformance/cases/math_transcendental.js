const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// Math's trigonometric, hyperbolic, logarithmic and rounding functions and
// constants.
const r = (x) => Number(x.toPrecision(12))
console.log(r(Math.acos(0.5)), r(Math.asin(0.5)), r(Math.atan(1)), r(Math.atan2(1, -1)), r(Math.cos(1)), r(Math.sin(1)), r(Math.tan(1)))
console.log(r(Math.acosh(2)), r(Math.asinh(1)), r(Math.atanh(0.5)), r(Math.cosh(1)), r(Math.sinh(1)), r(Math.tanh(1)))
console.log(Math.log10(1000), Math.log2(8), r(Math.log1p(1)), r(Math.expm1(1)), Math.sqrt(2), Math.cbrt(27), Math.pow(2, 10), Math.pow(NaN, 0), Math.pow(1, Infinity))
console.log(Math.floor(-1.5), Math.ceil(-1.5), Math.round(-2.5), Math.round(2.5), Math.trunc(-0.5), Math.sign(-3), Math.abs(-0), Math.f16round(1.337))
console.log(Math.LN10, Math.LN2, Math.LOG10E, Math.LOG2E, Math.SQRT2, Math.SQRT1_2, Math.E, Math.PI)
console.log(Math.acos(2), Math.asin(-2), Math.atanh(1), Math.acosh(0.5), Math.sqrt(-1), Math.log10(0), Math.hypot(), Math.hypot(NaN, Infinity))
