// Private names parse inside class bodies; psychoscript refuses them when
// the code runs, so a function holding one still compiles.
const L = (i, f) => { try { console.log(i, f()); } catch (e) { console.log("!", i, e.name, e.message); } };
L(0, () => { class A { static #c = 0; #x = 1; static inc() { return ++A.#c; } has(o) { return #x in o; } } return [A.inc(), new A().has({})].join(); });
L(1, () => { class A { #x = 1; get() { return this.#x; } } return typeof A; });
L(2, () => { class A { #m() { return 1; } run() { return this.#m(); } } return new A().run(); });
L(3, () => { class A { #x; f(o) { return o?.#x; } } return new A().f(null); });
L(4, () => { class A { #x; set(v) { this.#x = v; } } new A().set(1); return 2; });
L(5, () => { class O { #x; m() { class I { g(o) { return o.#x; } } return new I().g(this); } } return new O().m(); });
L(6, () => { function f() { class A { #x = 1; } } return typeof f; });
console.log("end");
return 1;
