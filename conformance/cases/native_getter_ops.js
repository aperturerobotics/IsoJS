// A getter that is a native function runs without a frame of its own: each
// read form gets its result in place.
function main() {
  const out = []
  const t = (f) => { try { out.push(f()) } catch (e) { out.push(e.name + ': ' + e.message) } }
  const o = {}
  Object.defineProperty(o, 'x', { get: Object.prototype.toString, set(v) { this.y = v }, configurable: true })
  t(() => Object.defineProperty(o, 'n', { get: Number.prototype.valueOf.bind(5) }) && 1)
  const k = { toString() { return 'x' } }
  t(() => o.x)
  t(() => o['x'])
  t(() => o[k])
  t(() => { o.x += '!'; return o.y })
  t(() => { o[k] += '?'; return o.y })
  t(() => { const { x } = o; return x })
  t(() => { const { [k]: x } = o; return x })
  t(() => { const { n } = o; return n })
  t(() => { o.n++; return o.n })
  class A { get v() { return 1 } }
  t(() => Object.defineProperty(A.prototype, 'w', { get: Object.prototype.toString }) && 1)
  class B extends A {
    m() { return [super.v, super.w, super['w']] }
  }
  t(() => new B().m())
  const arr = [1, 2]
  t(() => Object.defineProperty(arr, 0, { get: Array.prototype.join.bind(['a', 'b']) }) && 1)
  t(() => [arr[0], arr[1]])
  t(() => { const [p, q] = arr; return [p, q] })
  t(() => { let i = 0; return arr[i] })
  return out
}
main()
