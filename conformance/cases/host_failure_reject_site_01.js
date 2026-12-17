// host: fixture
const w = host.value("failure")
new Promise((_, r) => r(w)).catch(e => console.log("rejected", JSON.stringify(e.stack)))
function f() { return Promise.reject(host.value("failure")) }
f().catch(e => console.log("reject", JSON.stringify(e.stack)))
const z = host.value("failure")
async function g() { throw z }
g().catch(e => console.log("async", JSON.stringify(e.stack)))
await null; await null
