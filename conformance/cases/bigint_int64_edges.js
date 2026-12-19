'use strict';
const M = 9223372036854775807n, m = -9223372036854775808n;
const vals = [0n, 1n, -1n, 7n, -7n, 2n ** 30n - 1n, 2n ** 30n, -(2n ** 30n), -(2n ** 30n) - 1n, 2n ** 31n, 3037000499n, 3037000500n, -3037000500n, 4294967296n, M, M - 1n, m, m + 1n, 2n ** 64n, -(2n ** 64n), 2n ** 63n];
const out = [];
for (const a of vals) for (const b of vals) {
  const row = [a + b, a - b, a * b, a & b, a | b, a ^ b];
  if (b !== 0n) row.push(a / b, a % b);
  out.push(row.map(String).join(','));
}
let h = 0; for (const s of out) for (let i = 0; i < s.length; i++) h = (h * 31 + s.charCodeAt(i)) | 0;
console.log(out.length, h);
console.log(String(m / -1n), String(m % -1n), String(m * -1n), String(-1n * m), String(M + 1n), String(m - 1n));
try { 1n / 0n; } catch (e) { console.log(e.constructor.name, e.message); }
try { 1n % 0n; } catch (e) { console.log(e.constructor.name); }
try { 1n + 1; } catch (e) { console.log(e.constructor.name); }
const x = 2n ** 40n, y = 2n ** 40n;
console.log(x === y, Object.is(x * 1n, y), new Set([x, y, x + 0n]).size, new Map([[x, 1]]).get(y + 0n));
const s = 1073741823n + 1n, t = 1073741824n;
console.log(s === t, Object.is(s, t), [s].includes(t), [s].indexOf(t), typeof s);
console.log(String(-1073741824n - 0n), String(-1073741825n + 0n), String((2n ** 30n) - 1n + 0n));
