const log = []
async function* g() {
  try {
    log.push('start')
    const a = yield 1
    log.push('got ' + a)
    const b = yield Promise.resolve(2)
    log.push('got ' + b)
    yield 3
  } finally {
    log.push('finally')
  }
}
const it = g()
const ps = [it.next('x'), it.next('y'), it.next('z'), it.return(9), it.next()]
const rs = await Promise.all(ps)
log.push(JSON.stringify(rs))
async function* h() { try { yield 1 } catch (e) { log.push('caught ' + e); yield 2 } }
const i2 = h()
log.push(JSON.stringify([await i2.next(), await i2.throw('boom'), await i2.next()]))
const i3 = h()
try { await i3.throw('early') } catch (e) { log.push('early rejected ' + e) }
log.push(JSON.stringify(await i3.next()))
const i4 = h()
log.push(JSON.stringify(await i4.return(Promise.resolve(5))))
let order = []
async function* k() { order.push('k1'); yield 'a'; order.push('k2') }
const ik = k()
ik.next().then(r => order.push('r1 ' + r.value))
ik.next().then(r => order.push('r2 ' + r.done))
Promise.resolve().then(() => order.push('t1')).then(() => order.push('t2')).then(() => order.push('t3'))
await null; await null; await null; await null; await null
log.push(order.join(','))
const AGP = Object.getPrototypeOf(g.prototype)
log.push(typeof AGP.next, typeof AGP[Symbol.asyncIterator], AGP[Symbol.asyncIterator].call(7))
log.push(Object.prototype.toString.call(it))
try { await AGP.next.call({}) } catch (e) { log.push(e.constructor.name + ': ' + e.message) }
async function* r() { return Promise.resolve('rv') }
log.push(JSON.stringify(await r().next()))
async function* t() { throw new Error('bad') }
try { await t().next() } catch (e) { log.push('t ' + e.message) }
return log
