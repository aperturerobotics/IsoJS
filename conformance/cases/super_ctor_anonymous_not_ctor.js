const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
class B {}
t(() => { const C = class extends B {}; C.__proto__ = {}; return new C(); });
t(() => { class D extends B {} D.__proto__ = {}; return new D(); });
t(() => { const E = class extends B {}; E.__proto__ = Math.max; return new E(); });
t(() => { const F = class extends B {}; F.__proto__ = null; return new F(); });
t(() => { const G = class extends B {}; G.__proto__ = () => 1; return new G(); });
t(() => Reflect.setPrototypeOf);
t(() => typeof Object.setPrototypeOf);
