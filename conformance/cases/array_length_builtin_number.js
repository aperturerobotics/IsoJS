// An array length written from an object converts without calling its
// methods, by each write form: a Date gives its time, an array its text.
function main() {
  const out = []
  const t = (f) => { try { out.push(f()) } catch (e) { out.push(e.name + ': ' + e.message) } }
  const o = { valueOf() { out.push('called'); return 2 }, toString() { out.push('called'); return '2' } }
  t(() => { const a = [1, 2, 3]; a.length = o; return a })
  t(() => { const a = [1, 2, 3]; Reflect.set(a, 'length', o); return a })
  t(() => { const a = [1, 2, 3]; Object.assign(a, { length: o }); return a })
  t(() => { const a = [1, 2, 3]; a.length = [2]; return a })
  t(() => { const a = [1, 2, 3]; a.length = ['1']; return a })
  t(() => { const a = [1, 2, 3]; a.length = new Date(1); return a.length })
  t(() => { const a = [1, 2, 3]; a.length = '2'; return a })
  t(() => { const a = [1, 2, 3]; Object.defineProperty(a, 'length', { value: o }); return a })
  t(() => { const a = [1, 2, 3]; a.length = 2n; return a })
  return out
}
main()
