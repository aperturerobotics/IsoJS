// clock: now=0 zones=West:-90
// Date string formatters write zero padded fields directly: four digit years
// inside 0000..9999, signed six digit ISO years outside it, a minus sign on
// negative years in toUTCString and toDateString, and the time limits.
// Math.imul and >>> share the ToInt32 low 32 bit fold.
const ts = [0, -1, 1e3, 8.64e15, -8.64e15, -62198755200000, -62198755200001,
  253402300799999, 253402300800000, -62135596800000, 951782400000, 1e12 + 7]
const out = []
for (const t of ts) {
  const d = new Date(t)
  out.push([d.toISOString(), d.toUTCString(), d.toDateString(), d.toTimeString(), JSON.stringify(d)])
}
const nums = [0, -1, 1.9, -1.9, 2 ** 31, 2 ** 32 + 5, -(2 ** 32) - 5, 2 ** 53, 1e21, NaN, Infinity, -Infinity, 0x9e3779b1]
for (const a of nums) {
  out.push([Math.imul(a, 0x01000193), Math.imul(a, -7), a >>> 0, a | 0])
}
return out
