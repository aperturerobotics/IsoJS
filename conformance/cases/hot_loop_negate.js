// Unary minus inside a hot loop: numbers negate in place, and any other
// operand leaves for the generic path, which converts it.
const out = [];
let acc = 1;
for (let i = 0; i < 1000; i++) {
  acc = -acc;
}
out.push(acc);

// Zero negates to negative zero, NaN stays NaN, infinities flip.
const vals = [0, -0, NaN, Infinity, -Infinity, 1.5, -2];
const neg = [];
for (let i = 0; i < vals.length; i++) {
  neg.push(-vals[i]);
}
out.push(neg.map((x) => (Object.is(x, -0) ? "-0" : String(x))).join(" "));

// Strings, booleans, null, undefined, objects and BigInts in the same loop.
const mixed = ["3", "", "x", true, null, undefined, { valueOf() { return 4; } }, 5n, [7]];
const conv = [];
for (let i = 0; i < mixed.length; i++) {
  conv.push(String(-mixed[i]));
}
out.push(conv.join(" "));

// A symbol throws from inside the loop.
try {
  for (let i = 0; i < 3; i++) {
    const v = i < 2 ? i : Symbol("s");
    acc = -v;
  }
} catch (e) {
  out.push(e.constructor.name, acc);
}
console.log(out.join("|"));
