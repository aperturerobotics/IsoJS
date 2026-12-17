// Fill the shape table's root transitions before the first iterator result.
for (let i = 0; i < 700; i++) { const o = {}; o["root" + i] = i }
const step = [7][Symbol.iterator]().next()
console.log(JSON.stringify(step), Object.keys(step).join())
// Built-in text of a Buffer and of errors whose name or message is no string.
const u = new URL("https://a.example/")
const e1 = new Error("m"); e1.name = 5
const e2 = new Error(); e2.message = { x: 1 }; e2.name = "N"
const e3 = new Error("only message"); e3.name = ""
const e4 = new TypeError("t"); e4.name = undefined
for (const v of [Buffer.from("bé"), e1, e2, e3, e4]) { u.pathname = v; console.log(u.pathname) }
const h = new Headers()
h.set("x", e3)
console.log(h.get("x"))
// An accessor read on the wrong kind, its owner's constructor odd.
const tries = [() => Object.create(Map.prototype).size, () => Object.create(Set.prototype).size]
for (const t of tries) { try { t() } catch (e) { console.log(e.name, e.message) } }
Map.prototype.constructor = { name: 5 }
try { Object.create(Map.prototype).size } catch (e) { console.log(e.name, e.message) }
Set.prototype.constructor = 1
try { Object.create(Set.prototype).size } catch (e) { console.log(e.name, e.message) }
