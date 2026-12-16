const t = Object.assign({}, { a: 1 }, null, "xy", [7], { get g() { return 9 } })
console.log(t)
