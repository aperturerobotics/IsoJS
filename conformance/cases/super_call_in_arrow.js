const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
class B { constructor() { this.b = 1; } }
t(() => { class A extends B { constructor() { const f = () => super(); f(); } } return new A().b; });
t(() => { class A extends B { constructor() { const f = () => { super(); }; f(); f(); } } return new A().b; });
