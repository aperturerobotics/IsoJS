// Math.sumPrecise over mixed signs and exponents from a fixed generator,
// with repeated infinities and NaN payloads.
let seed = 12345
const rnd = () => (seed = (seed * 1103515245 + 12345) % 2147483648) / 2147483648
const out = []
for (let t = 0; t < 400; t++) {
  const n = 1 + Math.floor(rnd() * 6)
  const xs = []
  for (let i = 0; i < n; i++) {
    const e = Math.floor(rnd() * 140) - 70 + (t % 4 === 0 ? 900 : t % 4 === 1 ? -1000 : 0)
    const m = Math.floor(rnd() * 2 ** 20) * (rnd() < 0.5 ? -1 : 1) + (rnd() < 0.3 ? 0.5 : 0)
    xs.push(m * 2 ** e)
  }
  if (t % 5 === 0) xs.push(-xs[0])
  if (t % 7 === 0) xs.push(-(2 ** 32) * xs[0])
  out.push(Math.sumPrecise(xs))
}
console.log(out.join(" "))
const exact = [[2 ** 32, -1], [-(2 ** 32), 1], [2 ** 64, -(2 ** 32), -1], [-(2 ** 64), 2 ** 32, 1], [2 ** -1000, -(2 ** -1030)], [-(2 ** 33), 2 ** 32, -1]]
console.log(exact.map((s) => Math.sumPrecise(s)).join(" "), Math.sumPrecise([Infinity, Infinity]), Math.sumPrecise([-Infinity, -Infinity, 1]))
const f = new Float64Array(new Uint32Array([1, 0x7ff80000, 7, 0x7ff00000, 0, 0x7ff80000]).buffer)
console.log(Math.sumPrecise([f[0], f[1]]), Math.sumPrecise([f[1], f[2], f[0]]))
// A top chunk of -1 folded into the one below it.
console.log(Math.sumPrecise([-(3 * 2 ** 32), 2 ** 32, 2 ** 33, -0x195551cc18e6ef * 2 ** -58]))
