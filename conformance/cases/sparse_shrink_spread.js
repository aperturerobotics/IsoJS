// A far element makes an array sparse; each row then shortens or copies it
// and spreads it.
function main() {
  const out = []
  const t = (f) => { try { out.push(f()) } catch (e) { out.push(e.name + ': ' + e.message) } }
  const mk = () => { const a = [1, 2]; a[10000000] = 3; return a }
  t(() => { const a = mk(); Object.defineProperty(a, 'length', { value: 4 }); return [...a] })
  t(() => { const a = mk(); a.pop(); return a.length })
  t(() => { const a = mk(); a.pop(); return [...a].length })
  t(() => { const a = mk(); a.length = 3; return [...a] })
  t(() => { const a = mk(); return [...structuredClone(a)].length })
  t(() => { const a = mk(); delete a[10000000]; return [...a].length })
  t(() => { const a = mk(); return [...a].length })
  t(() => { const a = mk(); Object.defineProperty(a, 'length', { value: 10000000 }); return a.length })
  return out
}
main()
