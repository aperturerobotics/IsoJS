// Recursion that re-enters the VM through built-in callbacks: each level a
// built-in calls back into the program, until the native depth or the stack
// runs out, and the RangeError is catchable at the top.
function main() {
  const out = []
  const t = (f) => { try { out.push(f()) } catch (e) { out.push(e.name + ': ' + e.message) } }
  const deep = (call) => { let max = 0; const f = (n) => { max = n; return call(() => f(n + 1)) }; try { f(0) } catch (e) { return [e.name, e.message, max > 100] } return 'no limit' }
  t(() => deep((g) => [1].map(g)))
  t(() => deep((g) => [2, 1].sort(() => g())))
  t(() => deep((g) => JSON.parse('[1]', () => g())))
  t(() => deep((g) => 'a'.replace('a', () => g())))
  t(() => deep((g) => Reflect.apply(g, null, [])))
  t(() => deep((g) => g.call(null)))
  t(() => deep((g) => Reflect.get({ get x() { return g() } }, 'x')))
  t(() => deep((g) => Array.from({ length: 1 }, g)))
  t(() => deep((g) => new Map([[1, 1]]).forEach(g)))
  t(() => deep((g) => g.bind(null)()))
  t(() => deep((g) => [1].map(g.bind(null))))
  t(() => deep((g) => String({ toString: g })))
  return out
}
main()
