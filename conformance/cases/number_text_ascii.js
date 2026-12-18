// Number formatting and String() of primitives record their text as ASCII;
// reading lengths, characters and slices checks the recorded units.
const vals = [0, -0, 1.5, -12.25, 1e21, 1.5e-7, NaN, Infinity, -Infinity, 255, 2 ** 53]
for (const x of vals) {
  const parts = [String(x), x.toString(), x.toString(16), x.toFixed(2), x.toExponential(3), x.toPrecision(4)]
  console.log(parts.map((s) => s.length + ':' + s + ':' + s.charCodeAt(s.length - 1) + ':' + s.slice(1, 3)).join(' '))
}
for (const p of [undefined, null, true, false, 12345678901234567890n]) {
  const s = String(p)
  console.log(s.length, s, s.at(-1), s.indexOf('l'), s + 'é', (s + 'é').length)
}
