// host: fixture
// A call another thread completes: the run parks until it wakes, then goes
// on with what came back.
const a = host.away(1, "x")
const b = host.later(2)
console.log(JSON.stringify(await a), JSON.stringify(await b))
async function f() { const r = await host.away(3); return r[0] + 1 }
console.log(await f(), JSON.stringify(await Promise.all([host.away(4), host.away(5)])))
