// Counting loops with a numeric literal bound.
const out = [];
for (let i = 0; i < 2.5; i++) out.push(i);
for (let i = -3; i <= -1; i++) out.push(i);
for (let i = 5; i < 3; i++) out.push("never");
let n = 0;
for (let i = 0; i < 10; i++) {
  if (i % 2) continue;
  if (i > 6) break;
  for (let j = 0; j <= 2; ++j) n += i * j;
}
out.push(n);
function* gen() {
  for (let i = 0; i < 3; i += 1) yield i * 10;
}
out.push([...gen()].join(","));
var v;
for (v = 1; v < 1e3; v = v + 1) {}
out.push(v);
let s = 0;
for (let i = 0; i < 4; i++) {
  try {
    if (i === 2) continue;
    s += i;
  } finally {
    s += 100;
  }
}
out.push(s);
console.log(JSON.stringify(out));
