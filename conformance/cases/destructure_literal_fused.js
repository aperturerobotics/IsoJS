// A pattern bound from a fresh array or object literal binds its values as
// walking or reading the literal would; each line checks one behavior.
const out = [];

// Array literals: exact, longer, shorter, holes in the pattern, a swap.
const [a0, a1] = [1, 2];
out.push(a0, a1);
const [b0, b1, b2] = [1];
out.push(b0, String(b1), String(b2));
const [c0] = [1, 2, 3];
out.push(c0);
const [, d1, , d3] = [1, 2, 3, 4, 5];
out.push(d1, d3);
let p = "p", q = "q";
{
  const [x, y] = [q, p];
  out.push(x + y);
}

// A literal hole reads through Array.prototype, so it keeps the walk.
Array.prototype[1] = "proto";
const [h0, h1] = [0, , 2];
out.push(h0, h1);
delete Array.prototype[1];

// Repeated names keep the pattern's order.
var [r, r] = [1, 2];
out.push(r);
var { u: s, v: s } = { u: 1, v: 2 };
out.push(s);

// Names read before their declaration throw.
try {
  const [m, n] = [n, 1];
  out.push(m);
} catch (e) {
  out.push(e.constructor.name);
}
try {
  const { m2, n2 } = { m2: n2, n2: 1 };
  out.push(m2);
} catch (e) {
  out.push(e.constructor.name);
}

// Captured names see the bound values.
const fns = [];
for (let i = 0; i < 3; i++) {
  const [k, l] = [i, i * 10];
  const { w, z } = { z: l, w: k };
  fns.push(() => k + l + w + z);
}
out.push(fns.map((f) => f()).join("|"));

// Anonymous functions take no name from an array, and their key from an object.
const [fa] = [function () {}];
const { fo } = { fo: function () {} };
const { fx: fy } = { fx: () => 1 };
out.push(JSON.stringify(fa.name), fo.name, fy.name);

// Object literals: subset, reordered, renamed, and a missing key that reads
// through Object.prototype.
const { o1 } = { o0: 0, o1: 1, o2: 2 };
const { o3, o4: o5 } = { o4: 4, o3: 3 };
out.push(o1, o3, o5);
Object.defineProperty(Object.prototype, "miss", {
  get() {
    out.push("getter");
    return "inherited";
  },
  configurable: true,
});
const { miss } = { hit: 1 };
out.push(miss);
delete Object.prototype.miss;

// Elements evaluate in order, before any name binds.
const order = [];
const [e0, e1] = [(order.push("a"), 1), (order.push("b"), 2)];
const { g0, g1 } = { g1: (order.push("c"), 1), g0: (order.push("d"), 0) };
out.push(order.join(""), e0 + e1 + g0 + g1);

// A patched iterator method sees the literal.
const saved = Array.prototype[Symbol.iterator];
Array.prototype[Symbol.iterator] = function* () {
  out.push("iter " + this.length);
  yield "patched";
};
const [i0, i1] = [1, 2];
out.push(i0, String(i1));
Array.prototype[Symbol.iterator] = saved;
const [j0] = [7];
out.push(j0);

console.log(out.join(" "));
