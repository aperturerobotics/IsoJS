// for-of over generators the loop resumes in place: completion, break
// and throw closes, yield*, a running generator, labeled continue, a
// finally that overrides, a return from the body and deep nesting.
const log = []
function* g1(n) { try { for (let i = 0; i < n; i++) yield i; return 'R' } finally { log.push('fin' + n) } }
let s = 0
for (const x of g1(5)) s += x
log.push('sum' + s)
for (const x of g1(6)) { if (x === 2) break; log.push('b' + x) }
try { for (const x of g1(7)) { if (x === 1) throw new Error('body') } } catch (e) { log.push('c:' + e.message) }
function* g2() { yield 1; throw new Error('gen') }
try { for (const x of g2()) log.push('g2:' + x) } catch (e) { log.push('c2:' + e.message) }
function* g3() { yield* g1(3); yield* [10, 11]; return 9 }
for (const x of g3()) log.push('d' + x)
const it = g1(3)
it.next()
for (const x of it) log.push('rest' + x)
for (const x of it) log.push('never' + x)
function* g4() { yield 1; yield 2 }
const it4 = g4()
try { for (const x of it4) { for (const y of it4) log.push('in' + y) ; log.push('out' + x) } } catch (e) { log.push('c4:' + e.constructor.name) }
outer: for (const x of g1(3)) { for (const y of g1(2)) { if (y === 1) continue outer; log.push('l' + x + y) } }
function* g5() { const r = yield 1; log.push('got' + r); try { yield 2 } catch (e) { log.push('never') } }
for (const x of g5()) log.push('g5:' + x)
function* g6() { try { yield 1; yield 2 } finally { return 'override' } }
for (const x of g6()) { log.push('g6:' + x); if (x === 1) break }
function f7() { for (const x of g1(4)) if (x === 2) return 'ret' + x }
log.push(f7())
const arr = []
for (const x of (function* () { for (let i = 0; i < 3; i++) yield i * 2 })()) arr.push(x)
log.push(arr.join(','))
let depth = 0
function* rec(n) { if (n > 0) for (const x of rec(n - 1)) yield x + 1; else yield 0 }
for (const x of rec(50)) depth = x
log.push('depth' + depth)
console.log(log.join(' '))
