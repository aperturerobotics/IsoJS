// host: fixture
// Several reactions on one host promise run in the order they were added.
const p = host.later(1)
p.then(v => console.log("a", v[0]))
p.then(v => console.log("b", v[0]))
p.then(v => console.log("c", v[0]))
await p
const q = host.laterFail("Nope")
q.catch(e => console.log("x", e.message))
q.catch(e => console.log("y", e.message))
await q.catch(() => {})
