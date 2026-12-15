// Holes and indices past the end read through the prototype chain.
const out = [];
const a = [];
a[3] = 1;
out.push(String(a[1]), String(a[5]), a.length);
const b = [1, , 3];
out.push(String(b[1]), b.indexOf(undefined), b.includes(undefined), JSON.stringify(b));
Array.prototype[1] = "p";
Array.prototype[7] = "q";
out.push(a[1], b[1], String(a[2]), a[7], [0][7]);
b[1] = 2;
out.push(b[1]);
delete Array.prototype[1];
delete Array.prototype[7];
out.push(String(a[1]), String([0][7]));
// Index reads and writes inside a loop, over values and holes.
const c = new Array(6);
for (let i = 0; i < 6; i += 2) c[i] = i * 10;
let sum = 0, holes = 0;
for (let i = 0; i < 8; i++) {
  const v = c[i];
  if (v === undefined) holes++;
  else sum += v;
}
for (let i = 0; i < 6; i++) c[i] = (c[i] || 0) + 1;
out.push(sum, holes, c.join(","));
console.log(JSON.stringify(out));
