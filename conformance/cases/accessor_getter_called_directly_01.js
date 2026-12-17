// Built-in getters taken from their descriptors and called on receivers
// that do not inherit them, or on primitives.
const ta = Object.getPrototypeOf(Uint8Array.prototype)
const cases = [[Map.prototype, "size"], [Set.prototype, "size"], [ArrayBuffer.prototype, "byteLength"], [DataView.prototype, "buffer"],
  [ta, "length"], [ta, "byteOffset"], [Uint8Array.prototype, "byteLength"], [TextDecoder.prototype, "fatal"], [URL.prototype, "host"],
  [URLSearchParams.prototype, "size"], [RegExp.prototype, "global"], [Symbol.prototype, "description"]]
const call = (g, t) => { try { return String(g.call(t)) } catch (e) { return e.name + " " + e.message } }
for (const [p, k] of cases) {
  const d = Object.getOwnPropertyDescriptor(p, k)
  if (!d || !d.get) { console.log(k, "no getter", d && typeof d.value); continue }
  console.log(k, "|", call(d.get, {}), "|", call(d.get, 1), "|", call(d.get, Object.create(Object.create(p))), "|", call(d.get, new Map()))
}
// A receiver whose own chain changes its constructor's name to a getter.
const o = Object.create(Map.prototype)
Object.defineProperty(Map.prototype, "constructor", { get() { return { name: "G" } }, configurable: true })
try { o.size } catch (e) { console.log(e.message) }
Object.defineProperty(Map.prototype, "constructor", { value: { get name() { return "H" } }, configurable: true })
try { o.size } catch (e) { console.log(e.message) }
Object.defineProperty(Map.prototype, "constructor", { value: function Named() {}, configurable: true })
try { o.size } catch (e) { console.log(e.message) }
try { Object.create(o).size } catch (e) { console.log(e.message) }
