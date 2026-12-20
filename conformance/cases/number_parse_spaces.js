// Number, parseFloat, parseInt and BigInt trim JS whitespace: ASCII bytes,
// no break and other Unicode spaces, line separators and the byte order mark,
// but not U+0085. parseFloat and parseInt stop at trailing text.
const strs = ['', ' ', ' 5 ', '\t-0\n', ' .5 ', '5.', ' +7.25\r', '5 3', '1e3 ', ' 0x1f ',
  '\u00a0 12\u3000', '\ufeff-3.5\u2028', '\u008512', '12\u0085', ' Infinity ', ' -Infinity\t',
  '  99.125  ', ' 1.5x', '- 1', '  0012  ', '123456789012345 ', ' 1234567890123456 ']
const out = []
for (const s of strs) {
  let b
  try { b = String(BigInt(s)) } catch (e) { b = e.name }
  out.push([JSON.stringify(s), ...[Number(s), +s, parseFloat(s), parseInt(s), parseInt(s, 16)].map(String), b, Object.is(Number(s), -0)])
}
return out
