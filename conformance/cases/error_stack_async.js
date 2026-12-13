const out = [];
async function a() { await null; throw new Error("rej") }
async function b() { try { await a() } catch (e) { return e } }
out.push((await b()).stack);
const p = Promise.resolve().then(() => { throw new Error("then") });
try { await p } catch (e) { out.push(e.stack) }
try { await Promise.reject(new RangeError("direct")) } catch (e) { out.push(e.stack) }
async function c() { return null.z }
try { await c() } catch (e) { out.push(e.stack) }
const timer = await new Promise(r => setTimeout(() => r(new Error("timer")), 0)); out.push(timer.stack);
try { await Promise.all([Promise.reject(new Error("all"))]) } catch (e) { out.push(e.stack) }
try { await Promise.any([Promise.reject(1)]) } catch (e) { out.push(e.stack) }
return out;
