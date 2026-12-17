// host: fixture
const s = x => JSON.stringify(x.stack)
async function* ag() { await null; throw host.value("failure") }
ag().next().catch(e => console.log("agen", s(e)))
const ps = [1].map(async () => { await null; throw host.value("failure") })
ps[0].catch(e => console.log("mapped", s(e)))
const { promise, reject } = Promise.withResolvers()
reject(host.value("failure"))
promise.catch(e => console.log("resolvers", s(e)))
async function* ag2() { yield 1; throw host.value("failure") }
const it = ag2(); it.next(); it.next().catch(e => console.log("agen2", s(e)))
Promise.race([host.laterFail("failure")]).catch(e => console.log("race", s(e)))
const q = Promise.resolve().then(async () => { await null; null.x })
q.catch(e => console.log("thenAsync", s(e)))
await host.later(); await null; await null; await null; await null
