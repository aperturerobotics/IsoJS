// A for of loop whose head destructures an object binds fresh names each
// iteration. Only the pattern's own defaults and computed keys can read a
// name before its store, and they still see it uninitialized.
const out = []
const list = [{ a: 1, b: 'x' }, { a: 2, b: 'yy' }, { a: 3 }]
let s = ''
for (const { a, b } of list) s += a + ':' + b + ' '
out.push(s)

// A default may read an earlier name but not a later one.
s = ''
for (const { a, b = a * 10 } of list) s += b + ' '
out.push(s)
try {
  for (const { b = a, a } of list) s += b
} catch (e) {
  out.push(e.constructor.name)
}

// A computed key reads the name in its dead zone too.
try {
  for (const { [k]: k } of [{ k: 1 }]) out.push(k)
} catch (e) {
  out.push(e.constructor.name)
}

// Each iteration's closures keep that iteration's names.
const fs = []
for (const { a, b } of list) fs.push(() => a + String(b))
out.push(fs.map(f => f()).join(','))

// Nested patterns, rest and array heads without defaults.
s = ''
for (let { a, n: { m }, ...rest } of [{ a: 1, n: { m: 2 }, z: 3 }, { a: 4, n: { m: 5 } }]) {
  s += a + m + JSON.stringify(rest)
  a = 0
}
out.push(s)
s = ''
for (const [p, { q }] of new Map([[1, { q: 'u' }], [2, { q: 'v' }]])) s += p + q
out.push(s)

// A getter runs once per iteration and a throw from it leaves the loop.
let calls = 0
const g = { get a() { calls++; if (calls === 3) throw new Error('stop'); return calls } }
s = ''
try {
  for (const { a } of [g, g, g, g]) s += a
} catch (e) {
  out.push(s, e.message)
}

// The previous iteration's value never shows through a default.
s = ''
for (const { a = 'd' } of [{ a: 1 }, {}, { a: 3 }, {}]) s += a
out.push(s)

console.log(out.join('\n'))
