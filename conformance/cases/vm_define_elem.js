const k = "dyn"
const s = Symbol("s")
const o = { [k]: 1, [s]: 2, [1 + 1]: 3, [{ toString() { return "ts" } }]: 4, ["__proto__"]: 5 }
console.log(o, o[s], Object.getPrototypeOf(o) === Object.prototype)
const a = [1, ...[2, 3], , 4]
console.log(a.length, 3 in a)
