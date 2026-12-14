const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
t(() => { const C = class extends Object {}; Object.setPrototypeOf(C, {}); return new C(); });
t(() => { const C = class extends Object {}; Object.setPrototypeOf(C, () => 1); return new C(); });
t(() => { class D extends Object {} Object.setPrototypeOf(D, Math.max); return new D(); });
t(() => { const o = { m() { return super.x; } }; Object.setPrototypeOf(o, null); return o.m(); });
t(() => { const p = { m() { super.x = 1; } }; Object.setPrototypeOf(p, null); return p.m(); });
class B { get x() { return 1; } }
t(() => { class E extends B { m() { super.x = 2; return this.x; } } return new E().m(); });
t(() => { const o = { m() { super.y = 3; return this.y; } }; Object.setPrototypeOf(o, { get y() { return 1; } }); return o.m(); });
