// Number formatting and parsing edges: shortest digits, radix and decimal
// literal checks, parseFloat prefixes and array index keys.
const nums = [5e-324, 1.7976931348623157e308, 0.1 + 0.2, 9.999999999999999e22, 123e18, 4.35, 0.000001234, 1e21, 2 ** 53 + 2, 1 / 3, 2 / 3, 7.0000000000000002, 1.2345678901234567e-7, 9007199254740993, 0.3 - 0.1, 1e300 * 3.3, 4.940656458412465e-324, 2.2250738585072014e-308, 123456789012345680000]
for (const n of nums) console.log(String(n), n.toPrecision(5), n.toExponential(3))
let x = 1.1
for (let i = 0; i < 40; i++) { x = x * 1.37 + 0.013; console.log(x, -x, x / 1e10) }
const fixed = [[-1.25, 1], [-1.5, 0], [99.99999, 2], [9.995, 2], [-0.0000001, 2], [-0.0000001, 0], [0.5, 0], [-0.5, 0], [999.9999, 3], [1e20, 2], [-1e20, 2], [-12345.6789, 10], [1.005, 2], [-9.9999, 3], [0.0000009, 5], [-123.456, 20], [5e-7, 6], [-5e-7, 6]]
for (const [v, d] of fixed) console.log(v, d, v.toFixed(d))
for (const s of ["0x1G", "0b102", "0o78", "0x", "1e+5", "1e-5", "1e", "1e+", ".e1", "-Infinity", "+Infinity", " 12 ", "1_0", "0xff", "0X1f"]) console.log(JSON.stringify(s), Number(s), +s)
for (const s of [".", "-", "+", "-.", "-Infinity", "-Infinityx", "+Infinity", "-.5e", "1e+", "1.e3", "e5", "-0", " .5x"]) console.log(JSON.stringify(s), parseFloat(s), Object.is(parseFloat(s), -0))
const o = {}; o["4294967295"] = 1; o["4294967294"] = 2; o["01"] = 3; o["-1"] = 4; o["1.5"] = 5
console.log(Object.keys(o), JSON.stringify(o))
const a = []; a["4294967295"] = 1; a["4294967294"] = 2
console.log(a.length, Object.keys(a))
