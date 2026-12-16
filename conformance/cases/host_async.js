// host: fixture
// An asynchronous host call: its promise, the order it settles in against the
// program's own jobs, and what it rejects with.
const log = []
const p = host.later(1, 'a', [2], { b: new Date(0) })
log.push([typeof p, p instanceof Promise, Object.prototype.toString.call(p)])
Promise.resolve().then(() => log.push('micro'))
log.push(await p)
const order = []
const a = host.later('x').then((v) => order.push(v))
const b = host.pending('y').then((v) => order.push(v))
Promise.resolve().then(() => order.push('job'))
order.push('sync')
await Promise.all([a, b])
log.push(order)
const why = (e) => [e instanceof Error ? Object.getPrototypeOf(e).constructor.name : 'value', e?.name, e?.message ?? e, e?.stack?.split('\n')]
for (const n of ['located', 'error', 'failure', 'string', 'marker']) {
  log.push(await host.laterFail(n).then(() => 'none', why))
}
log.push(await host.later(Symbol.iterator).then(() => 'none', why))
log.push(await host.later(() => 1).then(() => 'none', why))
log.push(await host.later({ get g() { throw new RangeError('getter') } }).then(() => 'none', why))
async function named() {
  return await host.laterFail('located')
}
function plain() {
  return host.laterFail('failure')
}
log.push(await named().then(() => 'none', why), await plain().then(() => 'none', why))
const reads = []
const r = host.later({ get g() { reads.push('get'); return 2 } })
reads.push('after')
log.push(reads, await r)
return log
