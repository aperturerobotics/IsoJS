// known-broken: Error stack lacks call frames
const out = [];
function inner() { return new Error("in") }
function outer() { return inner() }
out.push(outer().stack);
const o = { method() { return new TypeError("m") } };
out.push(o.method().stack);
class K { constructor() { this.e = new RangeError("k") } static make() { return new K().e } }
out.push(K.make().stack);
const arrow = () => new Error("a");
out.push(arrow().stack);
try { null.x } catch (e) { out.push(e.stack) }
try { [1].map(function cb() { undefined.y }) } catch (e) { out.push(e.stack) }
function deep(n) { return n === 0 ? new Error("deep") : deep(n - 1) }
out.push(deep(15).stack);
class MyErr extends Error { constructor(m) { super(m); this.name = "MyErr" } }
out.push(new MyErr("sub").stack);
const named = new Error("x"); named.name = "Renamed"; out.push(named.stack);
const set = new Error("y"); set.stack = "custom"; out.push(set.stack);
async function a1() { await null; return new Error("async") }
async function a2() { return await a1() }
out.push((await a2()).stack);
const desc = Object.getOwnPropertyDescriptor(new Error("d"), "stack");
out.push([desc.writable, desc.enumerable, desc.configurable, typeof desc.value]);
return out;
