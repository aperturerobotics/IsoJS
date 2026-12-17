// The stack of errors whose stack property was deleted, replaced or never
// read, through throws, rejections and awaits.
function show(label, e) { console.log(label, String(e && e.stack).split("\n").length, typeof (e && e.stack)) }
const a = new Error("deleted")
delete a.stack
try { throw a } catch (e) { show("deleted", e) }
const b = new Error("number")
b.stack = 5
try { throw b } catch (e) { show("number", e) }
const c = new TypeError("defined")
Object.defineProperty(c, "stack", { value: undefined, writable: true })
try { throw c } catch (e) { show("undef", e) }
try { [1].map(() => { throw new RangeError("in map") }) } catch (e) { show("map", e) }
async function inner() { await null; throw new Error("inner") }
async function outer() { await inner() }
outer().catch(e => show("async", e))
async function rej() { const d = new Error("rej"); delete d.stack; return Promise.reject(d) }
rej().catch(e => show("rej", e))
async function waits() { try { await Promise.reject(new SyntaxError("w")) } catch (e) { show("await", e) } }
waits()
new Promise((_, r) => r(Object.assign(new Error("assign"), { stack: 1 }))).catch(e => show("assigned", e))
Promise.resolve().then(() => { throw new Error("then") }).catch(e => show("then", e))
