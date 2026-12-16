const o = { get w() { return 1 }, set w(v) {} }
const d = Object.getOwnPropertyDescriptor(o, "w")
console.log(o.w, d.get.name, d.set.name, d.enumerable, d.configurable)
