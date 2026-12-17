// Each operation that reads a built-in accessor's own slot hands out its
// getter, after which a plain read on a foreign receiver loses the label.
const m = (f) => { try { return String(f()) } catch (e) { return e.message.split(" called")[0] } }
const steps = [
  ["Map", () => ({ ...Map.prototype })],
  ["Set", () => Object.assign({}, Set.prototype)],
  ["ArrayBuffer", () => { for (const k in ArrayBuffer.prototype) {} }],
  ["DataView", () => Object.isFrozen(DataView.prototype)],
  ["TextDecoder", () => Object.hasOwn(TextDecoder.prototype, "encoding")],
  ["URLSearchParams", () => Object.getOwnPropertyDescriptors(URLSearchParams.prototype)],
  ["RegExp", () => Object.defineProperty(RegExp.prototype, "flags", {})],
  ["URL", () => Object.prototype.propertyIsEnumerable.call(URL.prototype, "href")],
  ["Uint8Array", () => Object.entries(Uint8Array.prototype)],
]
const keyOf = { Map: "size", Set: "size", ArrayBuffer: "byteLength", DataView: "byteOffset", TextDecoder: "encoding",
  URLSearchParams: "size", RegExp: "flags", URL: "href", Uint8Array: "byteLength" }
const protoOf = { Map, Set, ArrayBuffer, DataView, TextDecoder, URLSearchParams, RegExp, URL, Uint8Array }
for (const [n, step] of steps) {
  const p = protoOf[n].prototype, k = keyOf[n]
  const before = m(() => Object.create(p)[k])
  m(step)
  console.log(n, "|", before, "|", m(() => Object.create(p)[k]), "|", m(() => p[k]))
}
// URL setters on a foreign receiver, before and after the descriptor read.
const u = Object.create(URL.prototype)
console.log(m(() => { u.hash = "x" }), m(() => { u.origin = "x" }))
const hd = Object.getOwnPropertyDescriptor(URL.prototype, "hash")
console.log(m(() => { u.hash = "x" }), m(() => hd.set.call({}, "x")), m(() => hd.set.call(new URL("https://a.example/"), "y")))
// A getter copied onto another object, and read through super.
const g = Object.getOwnPropertyDescriptor(Map.prototype, "size").get
const o = Object.defineProperty({}, "count", { get: g })
console.log(m(() => o.count), m(() => Object.create(o).count))
// A copied getter read under another key answers as that key's getter.
const bl = Object.getOwnPropertyDescriptor(Uint8Array.prototype, "byteLength").get
const u8 = Object.defineProperty(new Uint8Array(3), "length", { get: bl })
const mp = Object.defineProperty(new Map([[1, 1]]), "count", { get: g })
console.log(m(() => u8.length), m(() => mp.count), m(() => Object.defineProperty(new Map(), "size", { get: g }).size))
const s = Object.getOwnPropertyDescriptor(Set.prototype, "size")
console.log(m(() => s.get.call(1)), m(() => s.get.call(undefined)), m(() => [new Set([1]), new Map()].map((x) => s.get.call(x)).join()))
