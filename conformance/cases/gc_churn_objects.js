// gc: on
// A loop that drops each object it makes runs past the live object limit,
// which only a collector that reuses freed slots allows.
let n = 0;
for (let i = 0; i < 2500000; i++) {
  const o = { i };
  n += o.i & 1;
}
n
