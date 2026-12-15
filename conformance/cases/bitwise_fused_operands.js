// Bitwise and shift operators fuse with an integer immediate and with local
// operands; these cover the number fast path and every fallback operand kind.
const xs = [0, -0, 1, -1, 5.7, -5.7, 2147483648, 4294967297, -2147483649, NaN, Infinity, -Infinity, 1e21, "12", "x", undefined, null, true, { valueOf() { return 6 } }]
const out = []
for (const x of xs) {
  out.push(x & 1, x | 0, x ^ 3, x << 1, x >> 1, x >>> 0, x << 33, x >> 32, x >>> 31)
  for (const y of [0, 1, 31, 32, 33, -1, 2.9, NaN, "3"]) {
    let a = x, b = y
    out.push(a & b, a | b, a ^ b, a << b, a >> b, a >>> b)
    let t = 7
    t &= b
    out.push(t)
    t = a
    t >>>= 1
    out.push(t)
  }
}
let s = 0
for (let i = 0; i < 1000; i++) { s = (s + i * 2654435761) >>> 0; s ^= s << 13; s |= 0 }
out.push(s)
const errs = []
try { let a = 1n; out.push(a & 1) } catch (e) { errs.push(e.name) }
try { let a = 1n, b = 2; out.push(a << b) } catch (e) { errs.push(e.name) }
const big = (a, b) => [String(a & b), String(a << b), String(a >> 1n)]
console.log(JSON.stringify(out.map(v => Object.is(v, -0) ? "-0" : v)))
console.log(errs.join(","), big(6n, 3n).join(","))
