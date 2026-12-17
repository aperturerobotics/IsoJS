// for-of loops over dense plain arrays step in the hot loop from the first
// back edge on; a hole, a change to the array mid-loop, the end and any other
// iterable leave it for the full step.
function sum(a) {
  let s = 0;
  for (const x of a) {
    s += x;
  }
  return s;
}
console.log(sum([]), sum([1]), sum([1, 2, 3, 4]), sum([1, , 3]), sum(['a', 'b', 'c']));
console.log(sum(new Set([1, 2, 3])), sum(new Map([[1, 2]]).values()), sum('abc'), sum(new Int8Array([1, 2, 3])));

function growing(a) {
  let n = 0;
  for (const x of a) {
    if (n < 5) a.push(x + 10);
    n++;
  }
  return n + ':' + a.join();
}
console.log(growing([1, 2]));

function shrinking(a) {
  let s = '';
  for (const x of a) {
    s += x;
    if (x === 2) a.length = 3;
  }
  return s;
}
console.log(shrinking([1, 2, 3, 4, 5]));

function holes(a) {
  let s = '';
  for (const x of a) {
    s += x + ',';
  }
  return s;
}
const sparse = [1, 2];
sparse[5] = 6;
console.log(holes([1, 2, , 4]), holes(sparse));

function labels(a) {
  let s = 0;
  for (const x of a) {
    if (x === 3) continue;
    if (x === 6) break;
    s += x;
  }
  return s;
}
console.log(labels([1, 2, 3, 4, 5, 6, 7]));

function nested(m) {
  let s = 0;
  for (const r of m) {
    for (const x of r) {
      s += x;
    }
  }
  return s;
}
console.log(nested([[1, 2], [], [3, 4, 5], [6]]));

function words(a) {
  let n = 0;
  for (const w of a) {
    if (w === 'x') n++;
  }
  return n;
}
console.log(words(['x', 'y', 'x', 'x', 'z']), words([1, 'x', null, 'x']));

function* gen() {
  yield 1;
  yield 2;
  yield 3;
}
console.log(sum(gen()), sum([1, 2, 3].entries().next().value));

// A counting body stays hot, so these holes and ends arrive inside it.
function count(a) {
  let n = 0;
  for (const x of a) {
    n++;
  }
  return n;
}
const late = [1, 2, 3, 4];
late[7] = 8;
console.log(count([1, 2, 3, , 5, 6]), count([1, 2, 3, 4, 5, , ]), count(late), count([1, 2, 3, 4, 5, 6, 7, 8]));
