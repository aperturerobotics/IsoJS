const t = (f) => { try { const r = f(); return typeof r === 'bigint' ? r + 'n' : String(r) } catch (e) { return e.name + ': ' + e.message } }
const log = []
// Operands whose valueOf, toString or Symbol.toPrimitive is a getter, under every operator kind.
const gv = (n) => ({ get valueOf() { log.push('gv'); return () => n } })
const gs = (s) => ({ valueOf: undefined, get toString() { log.push('gs'); return () => s } })
const gp = (n) => ({ get [Symbol.toPrimitive]() { log.push('gp'); return (hint) => (hint === 'string' ? 'S' + n : n) } })
const bad = { get valueOf() { throw new Error('getter threw') } }
const ops = [(a) => a + 1, (a) => 1 + a, (a) => a - 1, (a) => a * 2, (a) => a / 2, (a) => a % 2, (a) => a ** 2, (a) => a & 3, (a) => a | 8, (a) => a ^ 1, (a) => a << 1, (a) => a >> 1, (a) => a >>> 1, (a) => a < 2, (a) => 2 <= a, (a) => a > 2, (a) => a >= 2, (a) => a == 3, (a) => -a, (a) => +a, (a) => ~a, (a) => `${a}`, (a) => String(a), (a) => { let x = a; x++; return x }, (a) => { const o = { p: a }; o.p -= 1; return o.p }, (a) => { const o = [a]; o[0] **= 2; return o[0] }, (a) => ({ [a]: 1 }).hasOwnProperty('3'), (a) => [10, 20, 30, 40][a], (a) => 'abcdef'.charAt(a), (a) => a in { 3: 1 }]
for (const v of [gv(3), gs('3'), gp(3), gv(2n), gp(5n), bad]) console.log(ops.map((f) => t(() => f(v))).join(' | '), log.splice(0).length)
console.log(t(() => gv(1n) + 1), t(() => gv(1n) < 2n), t(() => gv(1n) == 1), t(() => gp(4n) >> 1n), log.splice(0).join(''))
// Counting loops whose limit or index converts by calling valueOf, a getter or Symbol.toPrimitive.
const lim = (n) => ({ valueOf() { log.push('lim'); return n } })
const seen = []
for (let i = 0; i < lim(3); i++) seen.push(i)
for (let i = 0; i <= lim(2); i++) seen.push(i)
const L = gv(2)
for (let i = 0; i < L; i++) seen.push('g' + i)
for (let i = 0; i <= gp(1); i++) seen.push('p' + i)
for (let i = { valueOf: () => 1 }; i < 3; i++) seen.push('o' + i)
for (let i = 0; i < 2n; i++) seen.push('b' + i)
console.log(seen.join(','), log.splice(0).join(''), t(() => { for (let i = 0; i < bad; i++); }))
