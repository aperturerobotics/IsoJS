// An array pattern assignment from a fresh array literal assigns as walking
// the literal would; each line checks one behavior.
const out = [];

// A swap, a running pair, holes, a longer and a shorter literal.
let a = 1, b = 2, c = 3;
[a, b] = [b, a];
out.push(a, b);
let f0 = 0, f1 = 1;
for (let i = 0; i < 10; i++) [f0, f1] = [f1, f0 + f1];
out.push(f0, f1);
[a, , b] = [7, 8, 9];
out.push(a, b);
[a, b, c] = [1];
out.push(a, String(b), String(c));
[a] = [5, 6];
out.push(a);

// Captured names are assigned in place.
let up = 0, down = 0;
const setBoth = (x, y) => {
  [up, down] = [x, y];
};
setBoth(3, 4);
out.push(up, down);

// A const target throws after the targets before it were assigned.
let p = "p", q = "q";
const k = "k";
try {
  [p, k, q] = ["P", "K", "Q"];
} catch (e) {
  out.push(e.constructor.name);
}
out.push(p, q, k);

// A target read before its declaration throws before any later one is set.
let early = "e";
try {
  [early, late] = [1, 2];
} catch (e) {
  out.push(e.constructor.name);
}
let late = "l";
out.push(early, late);

// Repeated names keep the pattern's order.
let r = 0;
[r, r] = [1, 2];
out.push(r);

// Member and pattern targets keep their own order.
const o = {};
let n = 0;
[o.x, [n]] = [1, [2]];
out.push(o.x, n);

// A patched iterator sees the literal.
const saved = Array.prototype[Symbol.iterator];
Array.prototype[Symbol.iterator] = function* () {
  out.push("iter " + this.length);
  yield "patched";
};
[a, b] = [1, 2];
out.push(a, String(b));
Array.prototype[Symbol.iterator] = saved;

// As an expression, the assignment's value is the array.
const v = ([a, b] = [3, 4]);
out.push(Array.isArray(v), v.length);

console.log(out.join(" "));
