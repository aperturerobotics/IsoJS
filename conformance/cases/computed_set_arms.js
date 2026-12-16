// Computed writes that reach the slow arms: a hole whose prototype has a
// setter, a new element on a non-extensible array, length changes, frozen
// and sealed arguments, and a prototype's own built-in
// accessor written through the prototype itself.
function main() {
  const out = []
  const t = (f) => { try { out.push(f()) } catch (e) { out.push(e.name + ': ' + e.message) } }
  const k = (n) => n
  t(() => { const seen = []; const p = []; Object.defineProperty(p, 1, { set(v) { seen.push(v) } }); const a = [0, , 2]; Object.setPrototypeOf(a, p); a[k(1)] = 9; return [seen, a.length, 1 in a] })
  t(() => { const a = [1, 2]; Object.preventExtensions(a); a[k(1)] = 5; a[k(5)] = 6; return a })
  t(() => { const a = [1, , 3]; Object.preventExtensions(a); a[k(1)] = 5; return a })
  t(() => { const a = [1, 2]; Object.freeze(a); a[k(0)] = 5; return a })
  t(() => { const a = [1, 2]; a[k('length')] = 4; return [a.length, 3 in a] })
  t(() => { const a = [1, 2, 3]; a[k('length')] = 1; return a })
  t(() => { const a = [1, 2]; a[k('length')] = { valueOf() { return 3 } }; return a.length })
  t(() => { const a = [1, 2]; a[k('length')] = -1; return a.length })
  t(() => { const a = []; a[k(5000)] = 1; a[k('length')] = 2; return [a.length, a] })
  t(() => { function f() { Object.freeze(arguments); arguments[k(0)] = 9; return [...arguments] } return f(1, 2) })
  t(() => { function f() { Object.preventExtensions(arguments); arguments[k(0)] = 9; return [...arguments] } return f(1, 2) })
  t(() => { function f() { arguments[k(5)] = 9; return arguments.length } return f(1, 2) })
  t(() => { const p = Map.prototype; p[k('size')] = 1; return 'ok' })
  t(() => { const p = URL.prototype; p[k('href')] = 'x'; return 'ok' })
  t(() => { const p = URL.prototype; p[k('origin')] = 'x'; return 'ok' })
  t(() => { const p = Object.getPrototypeOf(new URLSearchParams('')); p[k('size')] = 1; return 'ok' })
  t(() => { const f = function g() {}; f[k('name')] = 'x'; return f.name })
  t(() => { const b = (() => 1).bind(null); b[k('length')] = 3; return b.length })
  return out
}
main()
