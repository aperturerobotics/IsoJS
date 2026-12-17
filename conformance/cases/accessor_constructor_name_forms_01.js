// Which constructor values name a built-in accessor's prototype in its
// incompatible receiver error, read directly and through the descriptor.
const g = Object.getOwnPropertyDescriptor(Set.prototype, "size").get
const o = Object.create(Set.prototype)
class K {}
const fns = [function Named() {}, class Q {}, () => 1, Array, Array.prototype.map, K.bind(null), Object.create({ name: "inherited" }),
  { name: 5 }, { name: "" }, { name: Symbol.iterator }, Object.freeze({ name: "frozen" })]
for (const c of fns) {
  try { Object.defineProperty(Set.prototype, "constructor", { value: c, configurable: true, writable: true }) } catch (e) { console.log("define", e.message); continue }
  let a, b
  try { o.size } catch (e) { a = e.message.split(".prototype")[0] }
  try { g.call(o) } catch (e) { b = e.message.split(".prototype")[0] }
  console.log(JSON.stringify(a), JSON.stringify(b))
}
// The constructor inherited by the prototype rather than its own.
delete Set.prototype.constructor
try { o.size } catch (e) { console.log(e.message) }
try { Object.setPrototypeOf(Set.prototype, { constructor: { name: "Up" } }) } catch (e) { console.log("proto", e.message) }
try { o.size } catch (e) { console.log(e.message) }
try { g.call({}) } catch (e) { console.log(e.message) }
