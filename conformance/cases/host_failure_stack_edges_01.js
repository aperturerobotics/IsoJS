// host: fixture
// The stack of host failures: read before any handler, rejected through a
// promise, caught inside a built-in's callback, and with stack deleted.
function lines(e) { return e.stack === undefined ? "undef" : String(e.stack).split("\n").length }
const v = host.value("failure")
console.log("value", typeof v.stack, lines(v))
const w = host.value("failure")
new Promise((_, r) => r(w)).catch(e => console.log("rejected", e.name, lines(e)))
const x = host.value("failure")
Promise.reject(x).catch(e => console.log("reject", lines(e)))
const y = host.value("failure")
delete y.stack
new Promise((_, r) => r(y)).catch(e => console.log("deleted", lines(e)))
try { [1].forEach(() => host.fail("failure")) } catch (e) { console.log("forEach", e.name, lines(e)) }
new Promise(() => host.fail("failure")).catch(e => console.log("executor", e.name, lines(e)))
Promise.resolve().then(() => host.fail("failure")).catch(e => console.log("then", lines(e)))
host.laterFail("failure").catch(e => console.log("later", e.name, lines(e)))
try { host.fail("failure") } catch (e) { console.log("direct", lines(e)) }
try { JSON.parse("[1]", () => host.fail("failure")) } catch (e) { console.log("reviver", lines(e)) }
try { Array.from([1], () => host.fail("failure")) } catch (e) { console.log("from", lines(e)) }
await host.later(); await null; await null
