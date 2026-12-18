// for-in loops that end, break, nest and suspend around each other, so a
// finished loop's record must never be one a live loop still steps.
const o = { a: 1, b: 2, c: 3 };
const p = { x: 1, y: 2 };

// Nested loops, each inner one ending every outer pass.
let s = "";
for (let r = 0; r < 30; r++) {
  for (const k in o) {
    for (const j in p) s += k + j;
    s += "|";
  }
}
console.log(s.slice(0, 40), s.length);

// A generator suspended inside a for-in while other loops run to the end.
function* walk(obj) {
  for (const k in obj) yield k;
}
const g = walk({ m: 1, n: 2, q: 3 });
const got = [g.next().value];
for (let r = 0; r < 20; r++) for (const k in p) got.length;
got.push(g.next().value);
for (let r = 0; r < 20; r++) for (const k in o) got.length;
got.push(g.next().value, String(g.next().done));
console.log(got.join(","));

// A loop left by break keeps its record; the next loops still list keys.
let t = "";
for (let r = 0; r < 20; r++) {
  for (const k in o) { if (k === "b") break; t += k; }
  for (const k in p) t += k;
}
console.log(t.slice(0, 12), t.length);

// A for-of over a program's array ends in the same place; the array stays.
const arr = [10, 20, 30];
let u = 0;
for (let r = 0; r < 20; r++) {
  for (const v of arr) u += v;
  for (const k in o) u += o[k];
}
console.log(u, arr.join(","), arr.length);

// Different shapes, an array source and a string source in turn.
const srcs = [o, p, [7, 8], "hi", { z: 0 }, o];
let w = [];
for (let r = 0; r < 10; r++) for (const src of srcs) { let x = ""; for (const k in src) x += k; w.push(x); }
console.log(w.slice(0, 6).join(" "), w.length);
