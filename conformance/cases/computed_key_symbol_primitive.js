// A computed key whose conversion gives a symbol keys by that symbol in every
// form: object literal keys, class methods, static fields and accessors,
// destructuring, and element reads, writes and deletes.
function main() {
  const out = []
  const k = { [Symbol.toPrimitive]() { return Symbol.iterator } }
  const k2 = { toString() { return Symbol.toStringTag } }
  const s = { [k]: 6 }
  out.push(typeof s[Symbol.iterator], Object.keys(s))
  const r = {}; r[k] = 7; out.push(typeof r[Symbol.iterator], Object.keys(r))
  out.push(typeof ({ [Symbol.iterator]: 1 })[k])
  class C { [k]() { return 8 } static [k2] = 9 }
  out.push(typeof C.prototype[Symbol.iterator], C[Symbol.toStringTag])
  const g = { get [k]() { return 10 }, set [k2](v) { out.push('set ' + v) } }
  out.push(g[Symbol.iterator]); g[Symbol.toStringTag] = 'x'
  out.push(k in { [Symbol.iterator]: 1 })
  const d = {}; Object.defineProperty(d, k, { value: 11, enumerable: true }); out.push(d[Symbol.iterator])
  const { [k]: x } = { [Symbol.iterator]: 12 }; out.push(x)
  out.push(({ [Symbol.iterator]: 13 }).hasOwnProperty(k))
  const e = { [Symbol.iterator]: 1 }; out.push(delete e[k], Symbol.iterator in e)
  class P { get [Symbol.iterator]() { return 14 } } class Q extends P { m() { return super[k] } } out.push(new Q().m())
  const n = { [Symbol.iterator]: 15 }; out.push(n?.[k])
  const c = {}; c[k] ??= 16; out.push(c[Symbol.iterator])
  const u = { [Symbol.iterator]: 16 }; u[k]++; out.push(u[Symbol.iterator])
  const w = { [Symbol.iterator]: 1 }; w[k] += 17; out.push(w[Symbol.iterator])
  const bad = { [Symbol.toPrimitive]() { throw new EvalError('key') } }
  try { ({ [bad]: 1 }) } catch (err) { out.push(err.name + ': ' + err.message) }
  try { class B { [bad]() {} } } catch (err) { out.push(err.name + ': ' + err.message) }
  return out
}
main()
