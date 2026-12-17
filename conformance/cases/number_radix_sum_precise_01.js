// toString with a radix across magnitudes and rounding edges.
const xs = [0.5, 0.1, 1 / 3, 2 / 3, 0.9999999999999999, 1 - 2 ** -53, 123.456, 1e21, 2 ** 60 + 0.5, 1e-7, 5e-324, 2 ** -1074 * 3,
  Number.MAX_VALUE, 0.3, 255.99999999999997, 7.999999999999999, 1e300 / 7, 2 ** 52 + 0.5, 4503599627370495.5, 0.000001]
for (const r of [2, 3, 7, 8, 16, 32, 36]) console.log(r, xs.map((x) => x.toString(r)).join(" "), (-0.75).toString(r))
for (let i = 1; i < 40; i++) {
  const x = i / 7 + i * 1e-12
  console.log(i, x.toString(3), x.toString(35), (1 - i * 2 ** -53).toString(36), (i * 0.1 + 0.05).toString(5))
}
// Math.sumPrecise: overflow, infinities, NaN, cancellation, tiny sums and ties.
const M = Number.MAX_VALUE
const sets = [
  [M, M], [M, M, -M], [-M, -M], [M, -M, M, -M, M], [Infinity, -Infinity], [Infinity, 1], [-Infinity, -1], [NaN, 1], [Infinity, NaN],
  [1e308, 1e308, -1e308], [1, -1], [-0, -0], [-0, 0], [5e-324, -5e-324], [5e-324, 5e-324], [-5e-324, -5e-324, -5e-324],
  [1, 2 ** -53], [1, 2 ** -53, 2 ** -106], [1, -(2 ** -54)], [1, 2 ** -53, -(2 ** -106)], [-1, -(2 ** -53)], [-1, -(2 ** -53), 2 ** -106],
  [2 ** -1022, -(2 ** -1074)], [-(2 ** -1022), 2 ** -1074], [2 ** -1021, -(2 ** -1074)], [3 * 2 ** -1074, -(2 ** -1073)],
  [1e16, 1, -1e16], [1e16, 1, 1, 1], [-1e16, -1, -1, 2], [0.1, 0.2, 0.3, -0.6], [1e-300, -1e-300, 1e-310], [2 ** 1023, 2 ** 1023, -(2 ** 1023)],
  [M, 2 ** 970], [M, 2 ** 969], [M, 2 ** 969, 1], [-M, -(2 ** 969)], [-M, -(2 ** 970)], [M, 2 ** 969, -(2 ** 900)],
]
for (const s of sets) console.log(Math.sumPrecise(s))
const many = []
for (let i = 0; i < 5000; i++) many.push(((i * 7919) % 1000 - 500) * 2 ** ((i % 120) - 60))
console.log(Math.sumPrecise(many), Math.sumPrecise(many.map((x) => -x)), Math.sumPrecise(many.concat([M, -M])))
const neg = []
for (let i = 0; i < 3000; i++) neg.push(-(2 ** ((i % 200) - 100)) * 1.5, 2 ** ((i % 150) - 75))
console.log(Math.sumPrecise(neg))
