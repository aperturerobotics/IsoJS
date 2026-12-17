// Replacer lists and functions over objects with getters, symbol and
// non-enumerable keys, index keys and more than 64 properties.
const o = {a: 1, get g() { return 2; }, [Symbol.iterator]: 3}; Object.defineProperty(o, 'h', {value: 4, enumerable: false});
console.log(JSON.stringify(o), JSON.stringify(o, ['g', 'h', 'a']), JSON.stringify(o, (k, v) => v));
const p = {b: 1, 2: 'two', get g() { return 3; }};
console.log(JSON.stringify(p), JSON.stringify(p, ['2', 'g']), JSON.stringify([p], (k, v) => v));
const q = {x: 1}; console.log(JSON.stringify({q, get r() { return q; }}, ['q', 'r', 'x']));
const big = {}; for (let i = 0; i < 70; i++) big['k' + i] = i; Object.defineProperty(big, 'gg', {get() { return 'G'; }, enumerable: true}); Object.defineProperty(big, 'hid', {value: 0, enumerable: false}); big[5] = 'five';
console.log(JSON.stringify(big).length, JSON.stringify(big, ['k1', 'gg', '5']));
