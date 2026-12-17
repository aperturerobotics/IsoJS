// Redefining a read only property with the same value, and rethrowing a
// thrown boolean or symbol, compare by SameValue.
const s = Symbol.iterator
const o = Object.freeze({ b: true, s, n: null, u: undefined })
for (const [k, v] of [["b", true], ["b", false], ["s", s], ["s", Symbol.toStringTag], ["n", null], ["u", undefined]]) {
  try { Object.defineProperty(o, k, { value: v }); console.log(k, "same") } catch (e) { console.log(k, e.constructor.name) }
}
for (const v of [true, s, null, undefined, 1n]) {
  try { try { throw v } catch (e) { throw e } } catch (e) { console.log(typeof e, e === v) }
  try { try { throw v } finally { console.log("finally") } } catch (e) { console.log(typeof e) }
}
// A function whose name is not a string, or holds line breaks, in a stack
// across an await.
async function inner() { await null; throw new Error("boom") }
const named = async function () { await inner() }
Object.defineProperty(named, "name", { value: 42 })
const broken = { async ["a\nb c"]() { await inner() } }
async function main() {
  for (const f of [named, broken["a\nb c"]]) {
    try { await f() } catch (e) { console.log(e.stack.split("\n").map((l) => l.replace(/\(.*\)/, "(...)")).join("|")) }
  }
}
main()
