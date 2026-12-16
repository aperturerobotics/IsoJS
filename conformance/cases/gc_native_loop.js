// gc: on
// limits: heap=2000000
// A loop that calls a native every iteration still reaches its safe point,
// so dropped arrays it pushes into are collected.
let n = 0;
for (let i = 0; i < 200000; i++) {
  const t = [];
  t.push(i, i + 1, { i });
  n += t.length;
}
n
