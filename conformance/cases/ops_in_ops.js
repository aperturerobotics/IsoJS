const s = Symbol("s")
const o = { [s]: 1, 2: 3 }
console.log(s in o, 2 in o, "2" in o, 1n in [0, 1])
try { "a" in "str" } catch (e) { console.log(e.message) }
