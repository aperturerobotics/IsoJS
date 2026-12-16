// gc: on
// A loop that drops each string it builds runs past the live string limit.
let n = 0;
for (let i = 0; i < 4500000; i++) {
  const s = "k" + i;
  n += s.length & 1;
}
n
