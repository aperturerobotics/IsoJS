// A loop whose body calls a function never runs hot, so its length test
// reads the receiver's length in the frame loop: dense arrays answer
// directly, and every other receiver reads length as a property.
function walk(a, f) {
  let n = 0;
  for (let i = 0; i < a.length; i++) {
    f(a, i);
    n++;
  }
  return n;
}
const id = () => {};
console.log(walk([], id), walk([1, 2, 3], id), walk([1, , 3], id));

const grow = [1, 2];
console.log(walk(grow, (a, i) => { if (a.length < 6) a.push(i); }), grow.join());

const shrink = [1, 2, 3, 4, 5, 6];
console.log(walk(shrink, (a, i) => { if (i === 1) a.length = 3; }), shrink.length);

const sparse = [];
sparse[50] = 1;
console.log(walk(sparse, id));

const big = [1, 2];
big[2 ** 31] = 1;
let seen = 0;
for (let i = 0; i < big.length; i++) {
  id(big, i);
  seen++;
  if (seen === 5) break;
}
console.log(big.length, seen);

console.log(walk('abcd', id), walk(new Uint8Array(3), id), walk({ length: 4 }, id));

let reads = 0;
const getter = { get length() { reads++; return 3; } };
console.log(walk(getter, id), reads);

const setLen = [1, 2, 3, 4, 5];
setLen.length = 2;
console.log(walk(setLen, id));

const changes = [1, 2, 3];
console.log(walk(changes, (a, i) => { if (i === 0) a.length = 1; }));
