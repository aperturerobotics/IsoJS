// gc: on
// limits: heap=2000000
// The heap limit applies to what is still reachable: dropping what each
// iteration allocates lets the run allocate ten times the limit.
let n = 0;
for (let i = 0; i < 300000; i++) {
  const o = { i, a: [i, i] };
  n += o.a[1] & 1;
}
n
