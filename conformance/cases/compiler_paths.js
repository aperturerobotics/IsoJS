const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
const log = []
// Unsupported class members throw when the class is evaluated.
console.log(t(() => class { #x = 1 }), t(() => class { #m() {} }), t(() => class { get #g() { return 1 } }), t(() => class { static { } }), t(() => class { accessor x = 1 }), t(() => class { static accessor y }))
console.log(t(() => class Named { static #s = 1 }), t(() => { class D { #d } return D }), t(() => ({ k: class { #p } }).k))
// Updates, logical assignments and deletes through super.
class Base { get v() { log.push('get'); return this._v } set v(x) { log.push('set' + x); this._v = x } }
class Sub extends Base {
  constructor() { super(); this._v = 1 }
  inc() { return [super.v++, ++super.v, super.v--, --super.v, super['v']++, ++super['v']] }
  logic(k) { super.v &&= 'and'; super.v ||= 'or'; super.v ??= 'nn'; super[k] ||= 'k'; return this._v }
  del() { return t(() => delete super.v) }
  delk(k) { return t(() => delete super[k]) }
}
const sb = new Sub()
console.log(JSON.stringify(sb.inc()), sb._v, log.splice(0).join(' '))
sb._v = 0
console.log(sb.logic('v'), log.splice(0).join(' '), sb.del(), sb.delk('v'))
const ol = { __proto__: { set w(x) { log.push('pw' + x) }, get w() { return 0 } }, m() { super.w++; super.w ||= 5; return delete this.w } }
console.log(ol.m(), log.splice(0).join(' '))
// Labeled do-while loops with continue and break.
let n = 0
outer: do { n++; inner: do { if (n < 3) continue outer; break inner } while (true); if (n > 4) break outer } while (n < 10)
const seq = []
lab: do { seq.push(seq.length); if (seq.length > 2) break lab } while (true)
let k2 = 0
do k2++; while (k2 < 5)
console.log(n, seq.join(''), k2)
// Counted loops written with i = i + 1, i += 1, i = 1 + i and other update forms.
function forms(m) {
  const out = []
  for (let i = 0; i < m; i = i + 1) out.push(i)
  for (let i = 0; i < m; i += 1) out.push(i)
  for (let i = 0; i < m; i = 1 + i) out.push(i)
  for (let i = 0; i <= m; i = i + 2) out.push(i)
  for (let i = 0, j = 9; i < m; i = i + 1) out.push(j - i)
  let q = 0
  for (q = 0; q < m; q = q + 1) out.push(q)
  for (var v = 0; v < m; ++v) out.push(v)
  for (let i = 0; m > i; i++) out.push(i)
  for (let i = 0; i < m; i = i - -1) out.push(i)
  return out.join('')
}
console.log(forms(3), forms('2'), forms(2n === 2n ? 1 : 0))
// Constant expressions the compiler can fold.
const c1 = !true, c2 = ~5, c3 = !0, c4 = !(1), c5 = (1, 2), c6 = -(-3), c7 = !'', c8 = !NaN, c9 = typeof 1, c10 = void 0, c11 = !!'x', c12 = ~(~7), c13 = +true, c14 = 1 + (2 * (3)), c15 = 'a' + 1, c16 = 2 ** 10, c17 = !null, c18 = -0
console.log(c1, c2, c3, c4, c5, c6, c7, c8, c9, c10, c11, c12, c13, c14, c15, c16, c17, Object.is(c18, -0))
// Identifiers written with escapes, and await and yield as plain names.
var ab = 1, c\u{64} = 2
const await_ = 3
function plain() { var await = 4, yield = 5; return await + yield }
console.log(ab, cd, await_, plain(), t(() => { const \u{1d49c} = 6; return \u{1d49c} }))
// Tagged templates whose tag is a member, a computed member or an optional chain result.
const tags = { tag(s, ...v) { return this.p + s.raw.join('|') + v.join(',') }, p: 'P:' }
const nm = 'tag'
console.log(tags.tag`a${1}b${2}`, tags[nm]`x\n${3}`, t(() => (0, tags.tag).call({ p: 'Q:' }, Object.assign(['r'], { raw: ['R'] }), 9)), t(() => tags.missing`z`))
// Delete on parenthesized, chained and non-reference operands.
const dobj = { a: { b: 1 }, c: 2 }
console.log(delete (dobj.c), delete dobj?.a?.b, JSON.stringify(dobj), delete dobj.zz?.y, delete 5, t(() => delete dobj.a.b.c.d))
// Assignment to destructuring, member chains and logical forms on locals and globals.
let la = null, lb = 0, lc = 'set'
la ??= 'n'; lb ||= 'o'; lc &&= 'a'
const target = {}
;({ x: target.x, y: target['y'] = 'dy', ...target.rest } = { x: 1, z: 3 })
;[target.a, , ...target.b] = [1, 2, 3, 4]
console.log(la, lb, lc, JSON.stringify(target))
// for-of and for-in over unusual heads.
const fo = []
for (const [a, b = 'd'] of [[1], [2, 3]]) fo.push(a + b)
for (target.it of 'ab') fo.push(target.it)
for (const key in { p: 1, q: 2 }) fo.push(key)
for (let { length } of ['abc', 'de']) fo.push(length)
console.log(fo.join(','), t(() => { for (const x of 5) { } }), t(() => { for (const x in null) { return 'none' } return 'empty' }))
// Comma, void, typeof on undeclared and in with private-like names.
console.log((log.push('c1'), log.push('c2'), log.length), void log.push('v'), typeof undeclaredName, t(() => undeclaredName), log.splice(0).join(' '))
// Template tags read like callees: parenthesized members keep their receiver, comma expressions and super members.
const ptag = { tag(s) { return String(this && this.p) + s.raw.join('|') }, p: 'P:' }
class TB { tg(s) { return 'B' + this.n + s[0] } }
class TD extends TB { constructor() { super(); this.n = 4 } m() { return super.tg`sup` } k() { return super['tg']`ck` } }
console.log((ptag.tag)`p`, (0, ptag.tag)`q`, new TD().m(), new TD().k())
// Deleting through super evaluates a computed key before it fails.
const dsup = { __proto__: {}, m() { return t(() => delete super[(log.push('key'), 'k')]) } }
console.log(dsup.m(), log.splice(0).join(' '))
