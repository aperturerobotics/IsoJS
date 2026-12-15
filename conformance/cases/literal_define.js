// Object literal keys, computed keys, methods, and iterator results define own
// data properties; an inherited setter or getter never runs for them.
Object.defineProperty(Object.prototype, "zz", {
  set(v) { console.log("setter", v); },
  get() { return "inherited"; },
  configurable: true,
});
const k = "zz";
const o = { zz: 1, a: 2, a: 3 };
console.log(Object.keys(o).join(), o.zz, o.a);
const c = { [k]: 4 };
console.log(Object.keys(c).join(), c.zz);
const m = { zz() { return 5; } };
console.log(Object.keys(m).join(), m.zz());
const g = { get a() { return 6; }, a: 7 };
console.log(Object.keys(g).join(), g.a);
const d = { a: 8, get a() { return 9; } };
console.log(Object.keys(d).join(), d.a);
Object.defineProperty(Object.prototype, "value", { set(v) { console.log("value setter"); }, configurable: true });
for (const x of [10]) console.log(x);
function* gen() { yield 11; }
const r = gen().next();
console.log(r.value, r.done);
class P { zz = 12; }
console.log(new P().zz);
delete Object.prototype.zz;
delete Object.prototype.value;
const a1 = { x: 1, y: 2 };
const a2 = { x: 3, y: 4 };
a2.x = 5;
console.log(a1.x + a1.y, a2.x + a2.y);
