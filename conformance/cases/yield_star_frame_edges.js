// yield* over generators the VM enters as frames: throws, finally blocks,
// received values, returns, nesting, recursion, shared and running inners.
const out = []
function* thrower() { yield 1; throw new Error('boom') }
function* outer1() { try { yield* thrower() } catch (e) { out.push('caught ' + e.message); yield 9 } }
for (const x of outer1()) out.push(x)
function* inner2() { try { yield 1; yield 2 } finally { out.push('inner finally') } }
function* outer2() { try { yield* inner2() } finally { out.push('outer finally') } }
for (const x of outer2()) { out.push(x); break }
function* inner3() { const r = yield 'a'; out.push('got ' + r); return 'ret3' }
function* outer3() { const v = yield* inner3(); out.push('v ' + v); yield 'b' }
const g3 = outer3(); out.push(JSON.stringify(g3.next('x')), JSON.stringify(g3.next('y')), JSON.stringify(g3.next('z')))
function* walk(n) { if (n > 0) yield* walk(n - 1); yield n }
let s = 0; for (const x of walk(300)) s += x; out.push(s)
function* empty() { return 'e' }
function* outer4() { out.push('r4 ' + (yield* empty())); yield* [] ; yield* empty() }
out.push([...outer4()].length)
function* deep() { yield* (function* () { yield* (function* () { yield 1; yield 2 })() })() }
out.push([...deep()].join())
const g5 = outer3(); g5.next(); out.push(JSON.stringify(g5.return(7)))
function* inner6() { try { yield 1 } catch (e) { out.push('inner caught ' + e); yield 2 } }
function* outer6() { yield* inner6() }
const g6 = outer6(); g6.next(); out.push(JSON.stringify(g6.throw('t')), JSON.stringify(g6.next()))
const shared = inner2()
function* outer7() { yield* shared }
const a7 = outer7(); a7.next(); out.push(JSON.stringify([...outer7()]))
function* self() { yield* g8 }
const g8 = self(); try { g8.next() } catch (e) { out.push(e.name) }
console.log(out.join(' | '))
