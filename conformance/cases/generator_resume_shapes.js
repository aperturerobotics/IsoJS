// Generator methods resume, finish and throw into a paused generator.
const out = []
const tryIt = (f) => { try { return f() } catch (e) { return 'caught ' + (e instanceof Error ? e.message : e) } }
function* boom() { throw 'boom' }
const b = boom()
out.push(tryIt(() => b.next()), b.next())
function* fin() { try { yield 1; yield 2 } finally { out.push('fin') } }
const f = fin()
out.push(f.next(), f.return(9), f.next())
const f2 = fin()
out.push(f2.return(3), f2.next())
const f3 = fin()
f3.next()
out.push(tryIt(() => f3.throw('t')), f3.next())
function* catcher() { while (true) { try { yield 'w' } catch (e) { out.push('got ' + e) } } }
const c = catcher()
out.push(c.next(), c.throw('x'), c.return('r'))
function* echo() { let v = yield 'first'; while (true) v = yield v * 2 }
const e = echo()
out.push(e.next(7), e.next(2), e.next(5))
function* self() { yield s.next() }
const s = self()
out.push(tryIt(() => s.next()), s.next())
out.push(tryIt(() => fin.prototype.next.call({})), tryIt(() => Object.getPrototypeOf(fin.prototype).next.call(1)))
function* ret() { yield 1; return 'end' }
const r = ret()
out.push(r.next(), r.next(), r.next())
out.push(Object.getPrototypeOf(r) === ret.prototype, r[Symbol.iterator]() === r, typeof ret.prototype.next)
function* trycatchfin() { try { yield 1 } finally { return 'override' } }
const t = trycatchfin()
t.next()
out.push(t.return('ignored'))
return out
