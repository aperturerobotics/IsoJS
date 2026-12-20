// An await of a primitive in an async generator, its return on a finished
// generator and a for await over a sync iterator take one job each, as a
// fulfilled promise's reaction would; interleave them with plain promise
// jobs to pin the order.
const log = []
async function* gen() {
  yield 1
  log.push('after 1')
  yield Promise.resolve(2)
  log.push('after 2')
  yield 'three'
}
async function drive() {
  for await (const x of gen()) log.push('got ' + x)
}
async function sync() {
  for await (const x of [10, Promise.resolve(20), 30]) log.push('sync ' + x)
}
async function finished() {
  const g = gen()
  await g.return(7).then(r => log.push('ret ' + r.value + ' ' + r.done))
  const g2 = gen()
  await g2.next()
  log.push('ret2 ' + JSON.stringify(await g2.return(undefined)))
}
let tick = 0
const ticker = () => { if (tick < 30) { log.push('t' + tick++); Promise.resolve().then(ticker) } }
Promise.resolve().then(ticker)
await Promise.all([drive(), sync(), finished()])
return log.join(' ')
