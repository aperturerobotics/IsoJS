const log = []
function* g() { yield* [1, 2]; yield 3 }
function* inner() { try { const x = yield 'a'; log.push('got ' + x); yield 'b'; return 'R' } finally { log.push('inner-fin') } }
function* outer() { const r = yield* inner(); log.push('r=' + r); yield* 'xy'; return 'done' }
const o = outer(); const s = [o.next(), o.next(5), o.next(), o.next(), o.next(), o.next()]
const o2 = outer(); o2.next(); const ret = o2.return(9)
function* catcher() { try { yield 1 } catch (e) { log.push('caught ' + e); yield 2 } }
function* out3() { yield* catcher() }
const o3 = out3(); o3.next(); const th = o3.throw('E')
const o4 = (function* () { yield* [1, 2] })(); o4.next()
let te; try { o4.throw('X') } catch (e) { te = e.name + ':' + e.message }
const custom = { [Symbol.iterator]() { let i = 0; return { next(v) { log.push('next ' + v); return { value: i, done: i++ >= 2 } }, return(v) { log.push('ret ' + v); return { value: 'rv', done: true } } } } }
const o5 = (function* () { const r = yield* custom; log.push('cr ' + r) })()
const s5 = [o5.next('a'), o5.next('b'), o5.return('c')]
const o6 = (function* () { yield* { [Symbol.iterator]() { return { next() { return 5 } } } } })()
let e6; try { o6.next() } catch (e) { e6 = e.message }
let e7; try { [...(function* () { yield* 5 })()] } catch (e) { e7 = e.message }
const o8 = (function* () { try { yield* [1, 2] } finally { log.push('o8 fin') } })(); o8.next(); const r8 = o8.return(4)
return [[...g()], s, ret, th, te, s5, e6, e7, r8, log]
