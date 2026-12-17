// x == null and x != null before a branch compile to one nullish jump; the
// results match the unfused comparison for every kind of value.
const values = [null, undefined, 0, -0, NaN, '', 'null', false, true, 0n, 1n,
  {}, [], function () {}, Symbol.iterator, { valueOf() { return null } },
  { toString() { return 'undefined' } }, [null], [undefined]]

function eqNull(x) { if (x == null) return 'eq'; return 'ne' }
function neNull(x) { if (x != null) return 'ne'; return 'eq' }
function eqUndef(x) { if (x == undefined) return 'eq'; return 'ne' }
function neUndef(x) { if (x != undefined) return 'ne'; return 'eq' }
function notEq(x) { if (!(x == null)) return 'ne'; return 'eq' }
function orEq(x, y) { if (x == null || y) return 'a'; return 'b' }
function andNe(x, y) { if (x != null && y) return 'a'; return 'b' }
function cond(x) { return x == null ? 'eq' : 'ne' }
function joined(c, x, y) { if ((c ? x : y) == null) return 'eq'; return 'ne' }
function whileNe(a) { let i = 0; while (a[i] != null) i++; return i }
function leftNull(x) { if (null == x) return 'eq'; return 'ne' }
function value(x) { const r = x == null; return r }

const rows = []
for (const x of values) {
  rows.push([eqNull(x), neNull(x), eqUndef(x), neUndef(x), notEq(x), orEq(x, false),
    orEq(x, true), andNe(x, true), andNe(x, false), cond(x), joined(true, x, 1),
    joined(false, 1, x), leftNull(x), value(x)].join(','))
}
console.log(rows.join('\n'))

// A hot loop counts nullish entries across mixed kinds and leaves no stack.
function count(a) {
  let n = 0, m = 0
  for (let i = 0; i < a.length; i++) {
    const x = a[i]
    if (x == null) n++
    if (x != undefined) m += 2
  }
  return n * 1000 + m
}
const mixed = []
for (let i = 0; i < 3000; i++) mixed.push(i % 5 === 0 ? null : i % 7 === 0 ? undefined : i % 3 === 0 ? 'x' : i)
console.log(count(mixed), count([1, , 3, null]), whileNe([1, 2, 3, null, 5]), whileNe([0, '', false]))

// Nullish values held in locals reach the test inside the hot loop.
function locals(k) {
  let n = 0, m = 0, x = 0, y = 0
  for (let i = 0; i < k; i++) {
    x = i % 2 === 0 ? null : i
    y = i % 3 === 0 ? undefined : i
    if (x == null) n++
    if (y != null) m++
    if (x == undefined) n += 2
  }
  return n * 100000 + m
}
console.log(locals(3000), locals(0), locals(1))

// A getter's result is tested after it runs once.
let calls = 0
const o = { get v() { calls++; return calls > 2 ? null : calls } }
let seen = 0
for (let i = 0; i < 5; i++) if (o.v == null) seen++
console.log(seen, calls)
