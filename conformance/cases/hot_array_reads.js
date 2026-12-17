// Local loops that read array elements and a length run whole in the hot
// loop; each read the hot loop cannot answer (a hole, an index out of range
// or not an integer, a string, a sparse array, a typed array, an accessor)
// leaves it mid-loop for the full read.
function sum(a) {
  let s = 0;
  for (let i = 0; i < a.length; i++) {
    s += a[i];
  }
  return s;
}
console.log(sum([]), sum([1, 2, 3]), sum([1, , 3]), sum(['a', 'b']), sum([1.5, -2, NaN]));

function pastEnd(a) {
  let s = '';
  for (let i = 0; i <= a.length; i++) {
    s += a[i];
  }
  return s;
}
console.log(pastEnd([1, 2]));

function halves(a) {
  let s = 0;
  let u = 0;
  for (let i = 0; i < a.length; i++) {
    const x = a[i / 2];
    if (x === undefined) u += 1;
    else s += x;
  }
  return s + ':' + u;
}
console.log(halves([10, 20, 30, 40]));

function negative(a) {
  let s = 0;
  for (let i = -2; i < a.length; i++) {
    const x = a[i];
    if (x !== undefined) s += x;
  }
  return s;
}
console.log(negative([4, 5]));

function bound(o) {
  let n = 0;
  for (let i = 0; i < o.length; i++) {
    n += 1;
  }
  return n;
}
function firstFew(o) {
  let n = 0;
  for (let i = 0; i < o.length; i++) {
    if (i > 3) break;
    n += 1;
  }
  return n + ':' + o.length;
}
const holey = [];
holey[50] = 1;
const sparse = [];
sparse[2 ** 31] = 1;
console.log(firstFew(holey), firstFew(sparse), firstFew([1, 2]));
console.log(
  bound([7, 8, 9]),
  bound('abcd'),
  bound(holey),
  bound(new Uint8Array(6)),
  bound({ length: 2 }),
  bound({ get length() { return 3; } }),
  bound(function (a, b, c, d, e) {}),
);

function recordBound(o) {
  let n = 0;
  for (let i = 0; i < o.n; i++) {
    n += o.k;
  }
  return n;
}
console.log(recordBound({ n: 4, k: 2 }), recordBound({ k: 3, n: 2 }));

function strChars(s) {
  let n = 0;
  for (let i = 0; i < s.length; i++) {
    if (s[i] === 'a') n += 1;
  }
  return n;
}
console.log(strChars('banana'));

function holeThroughProto() {
  const a = [1, , 3];
  Array.prototype[1] = 20;
  const s = sum(a);
  delete Array.prototype[1];
  return s;
}
console.log(holeThroughProto(), sum([1, , 3]));

function keyed(a, k) {
  let s = 0;
  for (let i = 0; i < 3; i++) {
    const x = a[k];
    s += x;
  }
  return s;
}
const tagged = [1, 2];
tagged.extra = 5;
console.log(keyed(tagged, 'extra'), keyed(tagged, '1'), keyed(tagged, 'length'));

// Each comparison a loop test fuses with its branch, and operands the hot
// loop cannot compare (a string, a BigInt, an object, NaN) that leave it.
function tests(a, k) {
  let s = 0;
  for (let i = 0; i <= a.length - 1; i++) s += 1;
  for (let i = 0; i !== a.length; i++) s += 10;
  for (let i = a.length; i > k; i--) s += 100;
  for (let i = a.length; i >= k; i--) s += 1000;
  let j = 0;
  while (j === k) {
    j += 1;
    s += 10000;
  }
  return s;
}
console.log(tests([1, 2, 3], 0), tests([], 0), tests([1, 2], 1));
console.log(bound({ length: '3' }), bound({ length: 2n }), bound({ length: { valueOf() { return 2; } } }), bound({ length: NaN }));
function stringBound(lim) {
  let n = 0;
  for (let i = 'a'; i < lim; i += 'a') n += 1;
  return n;
}
console.log(stringBound('aaaa'));
