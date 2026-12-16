// A fused counting loop (the test compares two locals) whose counter or limit
// converts to a value the operator rejects: a Symbol from valueOf at the
// increment or at the compare, or a counter that turns to a symbol mid loop.
function main() {
  const out = []
  const t = (f) => { try { out.push(f()) } catch (e) { out.push(e.name + ': ' + e.message) } }
  const sym = { valueOf() { return Symbol.iterator } }
  t(() => { let k = 0, n = 3; for (let i = sym; i < n; i++) k++; return k })
  t(() => { let k = 0, n = sym; for (let i = 0; i < n; i++) k++; return k })
  t(() => { let k = 0, n = sym; for (let i = { valueOf() { return 0 } }; i <= n; i++) k++; return k })
  t(() => { let k = 0, n = 3; for (let i = { valueOf() { return k++ ? Symbol.iterator : 0 } }; i < n; i++) k++; return k })
  t(() => { let k = 0, n = { valueOf() { return k ? Symbol.iterator : 5 } }; for (let i = { valueOf() { return 0 } }; i < n; i++) k++; return k })
  t(() => { let k = 0, n = 3; for (let i = { valueOf() { return 0n } }; i < n; i++) k++; return k })
  return out
}
main()
