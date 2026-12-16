const k = Symbol("s")
const o = { [k]() { return super.constructor.name }, ["a" + 1]() { return 1 } }
console.log(o[k](), o[k].name, o.a1.name)
