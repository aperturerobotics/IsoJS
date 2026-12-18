// `in` with a number key on an array answers from its items when the item
// is present; holes, indices past the items and every other key or
// receiver ask the prototype chain as before.
const a = [10, , 30];
const keys = [0, 1, 2, 3, -0, -1, 1.5, NaN, Infinity, 2 ** 32, '0', '1', 'length'];
console.log(keys.map(k => k in a).join());

Array.prototype[1] = 'p';
Array.prototype[5] = 'q';
console.log(1 in a, 5 in a, 6 in a, 0 in [], 5 in []);
delete Array.prototype[1];
delete Array.prototype[5];
console.log(1 in a, 5 in a);

const sparse = [1, 2];
sparse[2 ** 31] = 3;
console.log(0 in sparse, 2 in sparse, 2 ** 31 in sparse, 2 ** 31 + 1 in sparse);

const shrunk = [1, 2, 3];
shrunk.length = 1;
console.log(0 in shrunk, 1 in shrunk);

const deleted = [1, 2, 3];
delete deleted[1];
console.log(0 in deleted, 1 in deleted, 2 in deleted);

console.log(0 in new Uint8Array(2), 2 in new Uint8Array(2), 0 in { 0: 1 }, 1 in { 0: 1 });
(function () { console.log(0 in arguments, 2 in arguments); })(1, 2);

let n = 0;
for (let i = 0; i < 5; i++) if (i in a) n++;
console.log(n);

try {
  0 in 1;
} catch (e) {
  console.log(e instanceof TypeError);
}
