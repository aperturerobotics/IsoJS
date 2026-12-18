// new on a class runs the constructor as a frame of the running loop; each
// line checks what that frame gives back or throws.
const out = [];
const log = (...a) => out.push(a.join(" "));

// A base constructor's result: the instance, or an object it returns.
class B { constructor(r) { this.k = 1; if (r !== undefined) return r; } }
log("plain", JSON.stringify(new B()), new B() instanceof B);
log("obj", JSON.stringify(new B({ o: 2 })), new B({ o: 2 }) instanceof B);
log("prim", JSON.stringify(new B(5)), JSON.stringify(new B("s")), JSON.stringify(new B(null)));
log("fn", typeof new B(function () {}));
class T { constructor() { this.a = 1; return this; } }
log("this", JSON.stringify(new T()));

// A derived constructor's result: the instance, an object, or a TypeError.
class D extends B { constructor(r) { super(); this.d = 2; if (r !== undefined) return r; } }
log("dplain", JSON.stringify(new D()), new D() instanceof D, new D() instanceof B);
log("dobj", JSON.stringify(new D([7])));
try { new D(3); } catch (e) { log("dprim", e.constructor.name); }
class N extends B { constructor() { return {}; } }
log("nosuper", JSON.stringify(new N()));
class U extends B { constructor() { } }
try { new U(); } catch (e) { log("unbound", e.constructor.name); }

// Throws from the body, a field initializer and a nested call are catchable,
// and the frames below keep running.
class E { constructor(x) { if (x) throw new Error("body " + x); this.ok = 1; } }
try { new E(1); } catch (e) { log("throw", e.message); }
log("after", JSON.stringify(new E(0)));
const bad = () => { throw new RangeError("field"); };
class F { a = 1; b = bad(); c = 3; }
try { new F(); } catch (e) { log("fieldthrow", e.constructor.name, e.message); }
class G { x = 4; constructor() { this.y = this.x + 1; } }
log("field", JSON.stringify(new G()));
class H extends G { z = 6; constructor() { super(); this.w = this.z + this.y; } }
log("dfield", JSON.stringify(new H()));
function f1() { new E(2); }
try { f1(); } catch (e) { log("nested", e.message); }

// Arguments, defaults, rest and the receiver reach the body.
class A { constructor(a, b = 9, ...r) { this.v = [a, b, r.length, arguments.length, this.constructor === A]; } }
log("args", JSON.stringify(new A(1).v), JSON.stringify(new A(1, 2, 3, 4).v));
class A2 extends A { }
log("nt", JSON.stringify(new A2(5).v), new A2(5) instanceof A2);

// new from a getter, a callback, a finally and a constructor itself.
const g = { get p() { return new G(); } };
log("getter", JSON.stringify(g.p));
log("map", JSON.stringify([1, 2].map(x => new B({ x })).map(o => o.x)));
function fin() { try { return 1; } finally { log("finally", JSON.stringify(new T())); } }
fin();
class L { constructor(n) { this.n = n; this.next = n > 0 ? new L(n - 1) : null; } }
let l = new L(50), c = 0;
while (l) { c++; l = l.next; }
log("chain", c);

// Unbounded recursion through new is a RangeError the caller catches.
class R { constructor() { new R(); } }
try { new R(); } catch (e) { log("deep", e.constructor.name); }
log("alive", JSON.stringify(new T()));

// A constructor that awaits nothing still returns synchronously to an async caller.
(async () => { const t = new T(); await null; log("async", JSON.stringify(t)); console.log(out.join("\n")); })();
