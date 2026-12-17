// host: fixture
const s = x => JSON.stringify(x.stack)
const a = host.value("failure")
function f() { throw a }
try { f() } catch (e) { console.log("caught", s(e)) }
const b = host.value("failure")
function g() { try { throw b } catch (e) { throw e } }
try { g() } catch (e) { console.log("rethrown", s(e)) }
const c = host.value("failure")
try { [1].map(() => { throw c }) } catch (e) { console.log("native", s(e)) }
const d = host.value("failure")
try { throw d } catch (e) { Promise.reject(e).catch(r => console.log("after", s(r))) }
async function h() { await null; throw host.value("failure") }
h().catch(e => console.log("asyncLater", s(e)))
async function k() { await host.laterFail("failure") }
k().catch(e => console.log("awaited", s(e)))
try { host.fail("failure") } catch (e) { console.log("direct", s(e)) }
await host.later(); await null; await null
