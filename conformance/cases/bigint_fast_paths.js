const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
const s = (x) => (typeof x === 'bigint' ? x + 'n' : String(x))
const L = 2n ** 200n + 12345n, N = -(2n ** 150n) - 7n
// Large arithmetic, bitwise operators, shifts and unary operators past 128 bits.
console.log([L + N, L - N, L * N, L / N, L % N, L & N, L | N, L ^ N, L & 255n, N | 1n, ~L, -N, L ** 1n, (-1n) ** 4n, (-1n) ** 3n, 1n ** L, 0n ** L, L ** 0n].map(s).join(' '))
console.log([L << 3n, L >> 3n, L >> 300n, N >> 300n, N >> 3n, L << -3n, N << -300n, 0n << L, 1n << 64n, (2n ** 62n) << 2n, -(2n ** 62n) << 70n, 5n >> -2n, 5n >> 200n, -5n >> 200n, (2n ** 127n - 1n) + 1n, -(2n ** 127n) - 1n, (2n ** 127n - 1n) * 2n].map(s).join(' '))
let a = 2n ** 127n - 1n, b = -(2n ** 127n)
a++; b--
let c = L; c--; c++
console.log(s(a), s(b), s(c), s(-(-(2n ** 127n))), s(~(2n ** 127n)), s((-(2n ** 127n)) / -1n), s((-(2n ** 127n)) % -1n))
console.log(t(() => L / 0n), t(() => L % 0n), t(() => 2n ** -1n), t(() => L ** L), t(() => 2n ** 2000000n), t(() => 1n << 2n ** 70n), t(() => L >>> 1n), t(() => 1n + 1), t(() => L << L))
// Comparisons of BigInts with numbers, infinities, NaN and strings, and loose equality.
console.log(L > 1e300, L < Infinity, N > -Infinity, L > NaN, L < NaN, 1n < 1.5, 2n > 1.5, L == 2 ** 200 + 12345, 2n ** 200n == 2 ** 200, L > '1', L < 'x', '0x10' == 16n, '0b11' == 3n, '0o7' == 7n, ' 12 ' == 12n, '-5' == -5n, '' == 0n, '1e3' == 1000n, 1n == true, N < -1e45, -(2n ** 1100n) < -Infinity, 2n ** 1100n > 1.7e308)
// BigInt() and BigInt.prototype.toString with radixes and large values; asIntN and asUintN.
console.log([BigInt('0x' + 'f'.repeat(40)), BigInt('0b101'), BigInt('0o17'), BigInt('  -123  '), BigInt(true), BigInt(''), BigInt(2 ** 80), BigInt(-0)].map(s).join(' '), t(() => BigInt('-0x1')), t(() => BigInt('0x')), t(() => BigInt('1.5')), t(() => BigInt(1.5)), t(() => BigInt(NaN)), t(() => BigInt(Symbol.iterator)), t(() => BigInt(undefined)), t(() => new BigInt(1)), t(() => BigInt('9'.repeat(400000))))
console.log(L.toString(16), N.toString(36), L.toString(), (255n).toString(2), (-255n).toString(undefined), t(() => L.toString(1)), t(() => L.toString(37)), t(() => BigInt.prototype.toString.call(1)), t(() => BigInt.prototype.valueOf.call(Object(3n)) === 3n), t(() => BigInt.prototype.valueOf.call({})), L.toLocaleString === BigInt.prototype.toLocaleString)
console.log([BigInt.asIntN(8, 255n), BigInt.asIntN(8, 128n), BigInt.asUintN(8, -1n), BigInt.asIntN(0, 5n), BigInt.asUintN(0, 5n), BigInt.asIntN(200, L), BigInt.asUintN(200, L), BigInt.asIntN(64, -(2n ** 63n)), BigInt.asUintN(64, -1n), BigInt.asIntN(130, 2n ** 129n), BigInt.asUintN(130, N), BigInt.asIntN(undefined, 5n), BigInt.asIntN(300, N), BigInt.asUintN(2 ** 40, 5n)].map(s).join(' '), t(() => BigInt.asIntN(-1, 1n)), t(() => BigInt.asUintN(2 ** 53, 1n)), t(() => BigInt.asIntN(8, 1)), t(() => BigInt.asUintN(2 ** 40, -1n)))
// Numbers from BigInts, and BigInts as numbers in Math and typed arrays.
console.log(Number(L), Number(N), Number(2n ** 1100n), Number(-(2n ** 1100n)), parseFloat(L), +String(L), t(() => +L), t(() => Math.max(1n)), new BigInt64Array([L])[0] === BigInt.asIntN(64, L), JSON.stringify({ toJSON() { return String(L) } }), t(() => JSON.stringify(L)))
// Small values through variables, so no constant folds them.
const p = [5n, -3n, 12n]
console.log(p.map((x) => [x | 2n, x & 6n, x ^ 1n, x << 2n, x >> 1n, x * x, x - 1n, x / 2n, x % 5n, x ** 3n].map(s).join(',')).join(' '), p.map((x) => [x < 4, x > 4.5, x <= 12n, x == 5, x === 5n, x < '6', x > '-4'].join(',')).join(' '))
console.log(['0x1F', '0X1f', '0b1', '0B1', '0o7', '0O7', '+12', '-12', '0x', '0b2', '1_000', '1n', '12e2', '  '].map((x) => t(() => s(BigInt(x)))).join(' '), ['0x1F', '+5', '-0x5', '0b', '9'.repeat(400), '-' + '9'.repeat(400), '0x' + 'f'.repeat(300)].map((x) => [5n < x, 5n > x, 5n == x].join(',')).join(' '))
