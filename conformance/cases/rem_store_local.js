// x = y % k in statement position stores the remainder straight into the
// local. Every dividend kind keeps the full operator, once and in a
// counting loop, and a throwing remainder leaves the local unchanged.
const show = (r) => Object.is(r, -0) ? "-0" : typeof r === "bigint" ? r + "n" : String(r);
function once(x) {
  let s = "init";
  try { s = x % 7; } catch (e) { return e.constructor.name + " " + show(s); }
  return show(s);
}
for (const x of [20, -20, 0, -0, 2.5, -9.5, NaN, Infinity, -Infinity, 2147483648, -2147483649, 4e300, "23", "q", true, null, undefined, 5n, { valueOf() { return 30; } }]) {
  console.log(show(x), once(x));
}
let s = 0;
for (let i = 0; i < 2000; i++) { s = (s + i * 7) % 1000003; }
console.log(s);
let t = 5, kinds = [];
for (let i = 0; i < 30; i++) { if (i === 10) t = "41"; if (i === 20) t = 2.75; t = (t + i) % 13; kinds.push(typeof t); }
console.log(show(t), kinds.join().length);
let u = 9;
for (let i = 0; i < 10; i++) { u = (u - 20) % 6; }
console.log(show(u));
let w = 4;
w = w % 1;
console.log(w, (w = 17 % 5), w);
