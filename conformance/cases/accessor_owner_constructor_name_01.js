// Built-in accessors read on an object that only inherits them, before and
// after the prototype's constructor changes.
const ta = Object.getPrototypeOf(Uint8Array.prototype)
const cases = [
  ["Map", Map.prototype, "size"], ["Set", Set.prototype, "size"], ["ArrayBuffer", ArrayBuffer.prototype, "byteLength"],
  ["DataView", DataView.prototype, "byteOffset"], ["TypedArray", ta, "length"], ["Uint8Array", Uint8Array.prototype, "byteLength"],
  ["TextDecoder", TextDecoder.prototype, "encoding"], ["URL", URL.prototype, "href"], ["URLSearchParams", URLSearchParams.prototype, "size"],
  ["RegExp", RegExp.prototype, "flags"], ["Symbol", Symbol.prototype, "description"], ["Buffer", Buffer.prototype, "length"],
]
const read = (p, k) => { try { return String(Object.create(p)[k]) } catch (e) { return e.name + " " + e.message } }
for (const [n, p, k] of cases) console.log(n, "|", read(p, k), "|", read(p, k) === read(p, k))
for (const [n, p, k] of cases) {
  Object.defineProperty(p, "constructor", { value: { name: "C" + n }, writable: true, configurable: true })
  console.log(n, "|", read(p, k))
  p.constructor = 0
  console.log(n, "|", read(p, k))
}
