// super() runs a class parent as a frame of the running loop; each line
// checks what the derived constructor sees when that frame returns or throws.
const out = [];
const log = (...a) => out.push(a.join(" "));

// The parent's instance becomes this and super()'s value; fields follow it.
class P { constructor(x) { this.x = x; } }
class C extends P { f = this.x + 1; constructor(x) { const t = super(x); this.same = t === this; } }
log("value", JSON.stringify(new C(2)));
class S extends P { constructor(...a) { super(...a); this.n = a.length; } }
log("spread", JSON.stringify(new S(7, 8, 9)), JSON.stringify(new S()));
class PA { constructor(x, ...r) { this.r = r; this.al = arguments.length; } }
class SA extends PA { constructor(...a) { super(...a); } }
log("spreadargs", JSON.stringify(new SA(1, 2, 3)), JSON.stringify(new SA()));
class FA extends PA { constructor() { super(4, 5); } }
log("fixedargs", JSON.stringify(new FA()));
class Dflt extends P { }
log("default", JSON.stringify(new Dflt(3)), new Dflt(3) instanceof Dflt);

// Three levels, with fields at each.
class L1 { a = 1; constructor() { this.l1 = this.constructor.name; } }
class L2 extends L1 { b = this.a + 1; constructor() { super(); this.l2 = this.b; } }
class L3 extends L2 { c = this.b + 1; constructor() { super(); this.l3 = this.c; } }
log("levels", JSON.stringify(new L3()), new L3() instanceof L1);

// A parent that returns an object or a primitive.
class RO { constructor() { return { ro: 1 }; } }
class RD extends RO { constructor() { super(); this.d = 2; } }
log("retobj", JSON.stringify(new RD()), new RD() instanceof RD);
class RP { constructor() { this.k = 1; return 5; } }
class RPD extends RP { constructor() { super(); this.d = 2; } }
log("retprim", JSON.stringify(new RPD()));
class DR extends P { constructor() { super(1); return [9]; } }
class DRD extends DR { constructor() { super(); this.z = 1; } }
log("derivedobj", JSON.stringify(new DRD()));

// A second super() runs the parent and then throws.
let runs = 0;
class Count { constructor() { runs++; } }
class Twice extends Count { constructor() { super(); try { super(); } catch (e) { log("twice", e.constructor.name, runs); } } }
new Twice();

// Throws from the parent, a field and the parent's field, caught in and out.
class Thrower { constructor(m) { if (m) throw new Error(m); } }
class Catch extends Thrower { constructor() { try { super("p"); } catch (e) { log("caught", e.message); } super(); this.ok = 1; } }
log("retry", JSON.stringify(new Catch()));
const bad = (m) => { throw new TypeError(m); };
class FB extends P { y = bad("field"); constructor() { super(1); } }
try { new FB(); } catch (e) { log("fieldthrow", e.constructor.name, e.message); }
class PF { y = bad("pfield"); }
class PFD extends PF { constructor() { try { super(); } catch (e) { log("pfield", e.message); } return {}; } }
log("pfd", JSON.stringify(new PFD()));
class NoSuper extends P { constructor() { } }
try { new NoSuper(); } catch (e) { log("nosuper", e.constructor.name); }

// An Error type parent still runs nested.
class E2 extends Error { constructor(m) { super(m); this.extra = 1; } }
const e2 = new E2("boom");
log("error", e2.message, e2.extra, e2 instanceof E2, e2 instanceof Error);

// Unbounded recursion through super() is a RangeError the caller catches.
class Deep extends P { constructor() { super(new Deep()); } }
try { new Deep(); } catch (e) { log("deep", e.constructor.name); }
log("alive", JSON.stringify(new C(5)));
console.log(out.join("\n"));
