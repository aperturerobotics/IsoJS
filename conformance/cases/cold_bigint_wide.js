// BigInts past 31 bits and past 64 bits: equality, keys, arithmetic.
const a = 2n ** 31n, b = a + 2n ** 32n;
const c = 2n ** 31n * 3n, d = (2n ** 63n) - 1n, e = -(2n ** 63n);
console.log(String(a), String(b), String(c), String(d), String(e));
console.log(a === 2147483648n, a === b, a == 2147483648, a < b, b > a);
console.log(Object.is(a, 2147483648n), Object.is(a, b), a !== b);
console.log(d + 1n, e - 1n, d * 2n, e / -1n, -e);
console.log(d + 1n === 2n ** 63n, (d + 1n) - 1n === d);
console.log(2147483647n + 1n, -2147483648n - 1n, 1073741823n + 1n, -1073741824n - 1n);
const m = new Map([[a, "a"], [b, "b"], [d, "d"]]);
console.log(m.get(2n ** 31n), m.get(b), m.get(d), m.get(a + 1n), m.size);
const s = new Set([a, b, 2n ** 31n, d, d - 0n, e]);
console.log(s.size, s.has(2n ** 63n - 1n), s.has(e));
console.log([a, b, d].includes(2n ** 32n + 2n ** 31n), [a, b, d].indexOf(d));
switch (b) { case a: console.log("a"); break; case 6442450944n: console.log("b"); break; }
console.log(typeof d, d.toString(16), e.toString(2).length, BigInt.asIntN(64, d + 1n), BigInt.asUintN(64, e));
console.log(b & 0xffffffffn, b >> 31n, a << 32n, ~d, d ^ e, Number(d), BigInt(2 ** 40));
console.log(String(9007199254740993n * 3n), 9007199254740993n % 1000n, -(2n ** 40n) % 7n);
let x = 1n; for (let i = 0; i < 70; i++) x *= 3n; console.log(String(x));
console.log([b, a, d, e, 0n].sort((p, q) => (p < q ? -1 : p > q ? 1 : 0)).join(","));
console.log(JSON.stringify({ k: String(d) }), `${e}`, a.toLocaleString === BigInt.prototype.toLocaleString);
