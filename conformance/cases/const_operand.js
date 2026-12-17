// Constant operands fused into their operator: Const then an arithmetic op,
// and a constant left of a local. Each runs on numbers, strings, objects,
// BigInts and -0, cold and then warm, and in a branch the constant reaches
// from both arms. Operands read through a property, as { v: x }.v, so the
// constant meets an expression rather than a local.
const out = []
function rem(x) { return { v: x }.v % 2147483648 }
function scale(x) { return { v: x }.v * 1.5 }
function sub(x) { return { v: x }.v - 0.25 }
function join(s) { return { v: s }.v + ',' }
function shr(x) { return { v: x }.v >>> 31.5 }
function key(i) { return 'k' + i }
function half(i) { return 0.5 * i }
function minus(i) { return 2.5 - i }
function pick(c, i) { return (c ? 'a' : 'b') + i }
const obj = { valueOf() { out.push('valueOf'); return 7 }, toString() { return 'O' } }
for (let r = 0; r < 3; r++) {
  out.push(rem(4294967297), rem(-1), rem(-2147483648), Object.is(rem(-0), -0), rem(1.5), rem(NaN))
  out.push(scale(2), scale('4'), sub(1), join('a'), join(1), join(obj), join(undefined), join(null))
  out.push(shr(-1), key(1), key(-0), key(1.5), key('x'), key(obj), key(undefined), key(null))
  out.push(half(3), half('8'), minus(1), minus(obj), pick(true, 1), pick(false, 2))
}
try { scale(1n) } catch (e) { out.push(e.constructor.name) }
try { key(Symbol.iterator) } catch (e) { out.push(e.constructor.name) }
out.push(key(2n), join(3n))
let m = new Map(), s = 0
for (let i = 0; i < 50; i++) m.set('k' + i, i)
for (let i = 0; i < 50; i += 7) s += m.get('k' + i)
let x = 12345
for (let i = 0; i < 20; i++) x = (x * 1103515245 + 12345) % 2147483648
out.push(m.size, s, x)
console.log(JSON.stringify(out))
