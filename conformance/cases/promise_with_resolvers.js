// known-broken: Promise.any of an empty list throws instead of rejecting
const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// Promise.withResolvers and allSettled's fulfilled and rejected records.
const { promise, resolve, reject } = Promise.withResolvers()
resolve(1); reject(2)
console.log(await promise, typeof reject)
const s = await Promise.allSettled([Promise.resolve(1), Promise.reject(new Error('x')), 3])
console.log(JSON.stringify(s.map((r) => [r.status, r.value, r.reason && r.reason.message])))
console.log(await Promise.any([Promise.reject(1), Promise.resolve(2)]), await Promise.any([]).catch((e) => e.name + ' ' + e.errors.length))
