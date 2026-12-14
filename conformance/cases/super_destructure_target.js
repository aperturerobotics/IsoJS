const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
class B {}
t(() => { class A extends B { m() { [super.x] = [1]; return 1; } } return new A().m(); });
t(() => { const o = { m() { ({ a: super.y } = { a: 2 }); return 1; } }; return o.m(); });
t(() => { const o = { m() { for (super.z of [1]) {} return 1; } }; return o.m(); });
t(() => { const o = { m() { for (super.z in { a: 1 }) {} return 1; } }; return o.m(); });
t(() => { const o = { m() { [...super.r] = [1, 2]; return 1; } }; return o.m(); });
t(() => { const o = { m() { [super.d = 3] = []; return 1; } }; return o.m(); });
t(() => { const o = { m() { ({ a: [super["k"]] } = { a: [1] }); return 1; } }; return o.m(); });
t(() => { const o = { m() { ({ ...super.q } = {}); return 1; } }; return o.m(); });
t(() => { const o = { m() { const f = () => { [super.x] = [1]; }; f(); return 1; } }; return o.m(); });
t(() => { const o = { m() { super.x = 5; super.x += 1; return this.x; } }; return o.m(); });
t(() => { const o = { m(c) { if (c) [super.x] = [1]; return 2; } }; return o.m(false); });
