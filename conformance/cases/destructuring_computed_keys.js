const k = 'a'
const { [k]: x0, ['b' + '']: y0 = 5 } = { a: 1, get b() { return 2 } }
let z; ({ [k]: z } = { a: 3 })
const { [k]: x, ...r } = { a: 1, b: 2, c: 3 }
let y, s, _b; ({ [k + '']: y, b: _b, ...s } = { a: 4, b: 5, d: 6 })
const out = []
for (let i = 0; i < 3; i++) { const { p, q } = { p: i, q: i * 2 }; out.push(p + q) }
return [x0, y0, z, x, r, y, s, out]
