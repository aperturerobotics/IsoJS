const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
t(() => { const o = { __proto__: null, m() { return super.x; } }; return o.m(); });
t(() => { const o = { __proto__: null, m() { super.x = 1; } }; return o.m(); });
t(() => { const o = { __proto__: { get y() { return 1; } }, m() { super.y = 3; return this.y; } }; return o.m(); });
t(() => { const o = { __proto__: { set y(v) {} }, m() { return super.y; } }; return String(o.m()); });
