const log = []
function* inner(n) { try { for (let i = 0; i < n; i++) yield i } finally { log.push('inner-fin') } }
for (const x of inner(5)) { if (x === 1) break }
const [a, b] = inner(5)
const sp = [...inner(3)]
function* outer() { try { for (const x of inner(3)) { yield x * 10 } } finally { log.push('outer-fin') } }
const g = outer()
const r1 = [g.next().value, g.next().value]
const r2 = g.return(7)
const g2 = outer(); const all = [...g2]
function* thrower() { yield 1; throw new Error('t') }
try { for (const x of thrower()) {} } catch (e) { log.push(e.message) }
function* nested() { for (const x of [1, 2]) { for (const y of inner(2)) yield [x, y] } }
const ns = [...nested()]
const g3 = inner(3); g3.next(); const rest = [...g3]
function* self() { const it = yield 1; return it }
const m = new Map([[1, 'a'], [2, 'b']]); const me = []
for (const [k, v] of m) me.push(k + v)
const [[k0]] = m
return [log, a, b, sp, r1, r2, all, ns, rest, me, k0]
