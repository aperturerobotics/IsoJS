// super property reads in places that are methods by the language but not
// written as one: field initializers, static fields, accessors and the
// constructor all read through the home object.
const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
class B { get y() { return "by"; } static get sy() { return "bsy"; } }
t(() => { class A extends B { x = super.y; } return new A().x; });
t(() => { class A extends B { static x = super.sy; } return A.x; });
t(() => { class A extends B { x = () => super.y; } return new A().x(); });
t(() => { class A extends B { constructor() { super(); this.z = super.y; } } return new A().z; });
t(() => { const o = { __proto__: { k: 3 }, get g() { return super.k; } }; return o.g; });
t(() => { const o = { __proto__: { k: 4 }, set s(v) { this.v = super.k + v; } }; o.s = 1; return o.v; });
t(() => { const o = { __proto__: { k: 5 }, f: function () { return 1; } }; return o.f(); });
t(() => { class A extends B { static m() { return super.sy; } } return A.m(); });
t(() => { class A extends B { x = (function () { return 1; })(); } return new A().x; });
console.log("end");
