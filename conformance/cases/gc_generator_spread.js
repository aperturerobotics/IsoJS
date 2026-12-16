// gc: on
// A spread of a generator that allocates past the collection trigger keeps
// every item the spread has taken so far.
function* gen() {
  for (let i = 0; i < 100000; i++) {
    for (let j = 0; j < 3; j++) ({ j });
    yield [i, "v" + i];
  }
}
const xs = [...gen()];
let sum = 0;
for (const [i, s] of xs) sum += i + s.length;
[xs.length, sum, xs[99999][1]]
