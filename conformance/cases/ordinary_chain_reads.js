// Reads that miss a receiver's own inline cache entry inside hot loops:
// absent keys, inherited data, getters and shadowing that appears mid loop.
const base = { k: 5 }
const mid = Object.create(base)
const leaf = Object.create(mid)
const bare = Object.create(null)
const objs = [{ a: { b: { c: 1 } } }, { a: null }, {}, { a: { b: null } }, leaf, bare]
let s = 0
for (let i = 0; i < 600; i++) {
  const o = objs[i % 6]
  s += o.a?.b?.c ?? 2
  s += o.k ?? 3
}
console.log(s)

let calls = 0
const withGetter = Object.create({ get g() { calls++; return 7 } })
const plain = { g: 1 }
let t = 0
for (let i = 0; i < 400; i++) {
  const o = i & 1 ? withGetter : plain
  t += o.g
}
console.log(t, calls)

const proto = { v: 1 }
const kids = [Object.create(proto), { v: 10 }]
let u = 0
for (let i = 0; i < 400; i++) {
  if (i === 200) proto.v = 100
  if (i === 300) kids[0].v = 1000
  u += kids[i & 1].v
}
console.log(u)

let missing = 0
for (let i = 0; i < 300; i++) {
  const o = i % 3 === 0 ? { x: 1 } : i % 3 === 1 ? Object.create({ y: 2 }) : {}
  if (o.y === undefined) missing++
}
console.log(missing)

const err = new Error('boom')
const holder = Object.create(err)
console.log(typeof holder.message, holder.message)

async function main() {
  const p = Promise.resolve(1)
  try {
    console.log(p.value)
  } catch (e) {
    console.log('caught', e.name)
  }
}
main()
