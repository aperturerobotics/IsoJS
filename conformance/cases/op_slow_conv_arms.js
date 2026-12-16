// Operators whose operand is an object with program conversion, in each form
// the compiler emits: a BigInt from valueOf in subtraction, a key whose
// toString runs in an element write, a computed class or object key, and
// the fused multiply-add forms.
function main() {
  const out = []
  const t = (f) => { try { out.push(f()) } catch (e) { out.push(e.name + ': ' + e.message) } }
  const big = { valueOf() { return 7n } }
  const key = (s) => ({ toString() { out.push('key ' + s); return s } })
  t(() => String(big - 2n))
  t(() => { let x = big; x -= 3n; return String(x) })
  t(() => { const y = big; const z = y - 1n; return String(z) })
  t(() => String(2n - big))
  t(() => { const holder = { p: {} }; holder.p[key('a')] = 1; return holder.p })
  t(() => { const holder = { p: {} }; holder.p[key('b')] = holder.p.q = 2; return holder.p })
  t(() => { const arr = [[0]]; arr[0][key('0')] = 9; return arr })
  t(() => { const o = { [key('c')]: 3 }; return o })
  t(() => { class C { [key('m')]() { return 4 } } return new C().m() })
  t(() => { class C { static [key('s')] = 5 } return C.s })
  t(() => { const o = { [Symbol.iterator]: 1, [{ toString() { return 'w' } }]: 2 }; return Object.keys(o) })
  t(() => { const s = { [{ [Symbol.toPrimitive]() { return Symbol.iterator } }]: 6 }; return typeof s[Symbol.iterator] })
  t(() => { const n = { valueOf() { return 3 } }; const m = { valueOf() { return 4 } }; let acc = 1; acc = n * m + acc; return acc })
  t(() => { const n = { valueOf() { return 3 } }; let acc = 1; acc += n * 2; return acc })
  t(() => { const n = { valueOf() { return 3n } }; let acc = 1n; acc = n * 2n + acc; return String(acc) })
  t(() => { const n = { valueOf() { throw new SyntaxError('mul') } }; let acc = 1; acc = n * 2 + acc; return acc })
  t(() => { const n = { valueOf() { return 2 } }; let a = 1; a = n * n + n * n; return a })
  t(() => { const n = { valueOf() { throw new SyntaxError('mm') } }; let a = 1; a = n * 3 + n * 4; return a })
  t(() => { const n = { valueOf() { return 2n } }; let a = 1; a = n * 3n + n * 4n; return String(a) })
  return out
}
main()
