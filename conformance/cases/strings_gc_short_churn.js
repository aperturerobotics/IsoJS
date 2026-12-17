// gc: on
let keep = [];
for (let i = 0; i < 300000; i++) {
  const a = String(i);
  const b = "y".repeat(40) + i;
  const c = "é" + i;
  if (i % 50000 === 0) keep.push(a, b, c);
}
console.log(keep.length, keep[keep.length - 1].length, keep.join("").length);
