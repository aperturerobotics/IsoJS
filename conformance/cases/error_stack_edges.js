const out = [];
function f() { JSON.parse("{") }
try { f() } catch (e) { out.push(e.stack) }
try { [3, 1].sort((a, b) => { throw new Error("s") }) } catch (e) { out.push(e.stack) }
function g() { try { null.q } catch (e) { throw e } }
try { g() } catch (e) { out.push(e.stack) }
const e1 = new Error("w"); e1.name = "N1"; const d1 = Object.getOwnPropertyDescriptor(e1, "stack"); out.push(d1.value);
const e2 = new Error("w"); Object.defineProperty(e2, "stack", { enumerable: false }); e2.name = "Late"; out.push(e2.stack);
const e3 = new Error("w"); e3.stack = undefined; out.push(String(e3.stack));
const e4 = new Error("w"); delete e4.stack; out.push(String(e4.stack), "stack" in e4);
class A { constructor() { this.e = new Error("imp") } } class B extends A {} out.push(new B().e.stack);
const e5 = new Error("w"); Object.defineProperty(e5, "name", { get() { return "G" } }); out.push(e5.stack);
const e6 = new Error({ toString() { return "obj" } }); out.push(e6.stack);
out.push(new Error().stack, new Error("").stack);
const o = { get p() { return new Error("getter") } }; out.push(o.p.stack);
const e7 = Object.create(new Error("proto")); out.push(e7.stack);
out.push(Error("nonew").stack);
const lines = "\n\n  " + "x"; const k = () => { return new Error("tpl") }; out.push(`${k().stack}`);
function* gen() { yield new Error("gen") } out.push(gen().next().value.stack);
out.push(structuredClone(new Error("clone")).stack);
try { undefinedVar } catch (e) { out.push(e.stack) }
try { new (class { constructor() { throw new TypeError("ctor") } })() } catch (e) { out.push(e.stack) }
return out;
