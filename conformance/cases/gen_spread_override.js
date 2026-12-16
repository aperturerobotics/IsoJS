// Spreading a started generator, one whose Symbol.iterator is overridden, and
// a generator spread into a call.
function main() {
  const out = []
  function* g() { yield 1; yield 2; yield 3 }
  const a = g(); a.next(); out.push([...a])
  const b = g(); b[Symbol.iterator] = function () { return [9][Symbol.iterator]() }; out.push([...b])
  const c = g(); out.push(Math.max(...c))
  const d = g(); d.next(); d.next(); d.next(); out.push([...d])
  const e = g(); out.push(Array.from(e)); out.push([...e])
  return out
}
main()
