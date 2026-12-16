const show = (x) => (Object.is(x, -0) ? '-0' : String(x))
// Constant declarations whose initializers fold: bitwise and shift operators wrap to 32 bits and mask the count.
const A = 0xffffffff, B = 2 ** 32 + 5, C = -1, D = 3.9, E = NaN, F = Infinity
const and1 = A & B, or1 = C | D, xor1 = A ^ D, shl1 = D << 33, shl2 = C << 31, sar1 = C >> 40, sar2 = A >> 1, ushr1 = C >>> 0, ushr2 = C >>> 33, nanbits = E | F
console.log([and1, or1, xor1, shl1, shl2, sar1, sar2, ushr1, ushr2, nanbits].map(show).join(' '))
const lt = 1 < 2, le = 2 <= 2, gt = E > 1, ge = -0 >= 0, se = -0 === 0, sne = E !== E, lt2 = F < -F, ge2 = (1 / 0) >= F
console.log(lt, le, gt, ge, se, sne, lt2, ge2)
// Unary operators, remainders and division by zero.
const n1 = -(-0), n2 = +(-0), n3 = ~D, n4 = !E, n5 = !0.5, n6 = !null, n7 = !undefined, n8 = !(!true), n9 = -5 % 3, n10 = 5 % -0, n11 = -0 % 5, n12 = 1 / -0, n13 = ~~(2 ** 31)
console.log([n1, n2, n3, n4, n5, n6, n7, n8, n9, n10, n11, n12, n13].map(show).join(' '))
// Constants built from other constants, used in later expressions, closures and loops.
const K1 = A & 0xff, K2 = K1 << 4, K3 = (K2 | K1) ^ 7, K4 = K3 > 100, K5 = (K1 + K2) * 2 - K3 / 3
const useLater = () => [K1, K2, K3, K4, K5].map(show).join(',')
console.log(useLater())
const arr = [1, 2, 3, 4, 5, 6, 7, 8]
const OFF = 1 + 1, IDX = 3 & 1
let acc = 0
for (let i = 0; i < 4; i++) acc += arr[i + OFF] * (i & IDX)
console.log(acc, arr[IDX + OFF], arr[OFF + 0])
// Nesting beyond the folding depth and budget, which compiles the expression instead.
const deep = ((((((((((((((((((((((((((((((((((((((((((((((((((((((((((((((((((((((1)))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))) + 1, deep2 = -((((((((((((((((((((((((((((((2))))))))))))))))))))))))))))))
const wide = 1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1, wide2 = 1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1+1
console.log(deep, deep2, wide, wide2)
// Initializers that do not fold: strings, BigInts, objects, calls and reads before the declaration.
const s1 = 'a' + 1, b1 = 1n << 3n, o1 = { v: 1 }.v | 2, c1 = Math.max(1, 2) & 3, u1 = undefined === undefined, m1 = null >= 0
console.log(s1, String(b1), o1, c1, u1, m1)
const early = () => LATE * 2
const LATE = 21 & 0xff
console.log(early())
function tdz() { try { return BEFORE } catch (e) { return e.name } finally { } }
console.log(tdz())
const BEFORE = 1
switch (3) { case 3: { const SW = 4 << 1; console.log(SW) } }
switch (1) { case 1: const SW2 = 2 | 1; console.log(SW2); break }
class Holder { static get v() { return HC } }
const HC = 9 ^ 3
console.log(Holder.v)
// Folds that stop: a non-number operand, a switch-scoped constant and a closure reached before the declaration.
const ne1 = 1 !== 2, ne2 = 3 !== 3, nb = 1 + true, nn = 1 - null, nu = 2 * undefined
console.log(ne1, ne2, nb, nn, nu)
switch (2) { case 2: const SW3 = 5; const SW4 = SW3 + 1; console.log(SW4) }
function readsLater() { const R = LATER2 * 2 + 1; return R }
let early2
try { early2 = readsLater() } catch (e) { early2 = e.name }
const LATER2 = 3 << 2
console.log(early2, readsLater())
function outerFn() { const IN = 7 & 5; const inner = () => { const J = IN << 1; return J }; return inner() }
console.log(outerFn())
const FLAG = 2 > 1
let sumB = 0
for (let i = 0; i < 3; i++) sumB += String(arr[i + FLAG])
console.log(sumB)
