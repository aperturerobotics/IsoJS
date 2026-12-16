const a = [1, 2]
console.log({ ...a }, { ..."hi" }, { ...null }, { ...1 }, { ...{} })
const p = Object.create({ inh: 1 })
p.own = 2
console.log({ ...p })
