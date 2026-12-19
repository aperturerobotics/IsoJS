// A for of loop over Object.entries(o) whose head unpacks plain names
// steps the entries of a data object without making the pairs; anything
// else, or a body that needs the pair, takes the call and the pairs.
const out = []
const o = { a: 1, b: 2, c: 3 }
let s = ''
for (const [k, v] of Object.entries(o)) s += k + v
out.push(s)

// The entries are read when the loop starts.
s = ''
const m = { x: 1, y: 2 }
for (const [k, v] of Object.entries(m)) {
  delete m.y
  m.z = 9
  s += k + v
}
out.push(s)

// break, continue, return and a throw leave the loop.
s = ''
for (const [k, v] of Object.entries(o)) {
  if (k === 'a') continue
  if (k === 'c') break
  s += k + v
}
out.push(s)
function first(x) {
  for (const [k, v] of Object.entries(x)) return k + v
  return 'none'
}
out.push(first(o) + ' ' + first({}))
try {
  for (const [k] of Object.entries(o)) if (k === 'b') throw new Error('at ' + k)
} catch (e) {
  out.push(e.message)
}
outer: for (const [k1] of Object.entries(o)) {
  for (const [k2] of Object.entries(o)) {
    if (k2 === 'b') continue outer
    if (k1 === 'c') break outer
    out.push(k1 + k2)
  }
}

// Fewer or more names, and holes.
s = ''
for (const [k] of Object.entries(o)) s += k
for (const [, v] of Object.entries(o)) s += v
for (const [k, v, w] of Object.entries(o)) s += typeof w
out.push(s)

// Another receiver with the same method, another method, an array, a
// getter, integer keys and a non object.
const alias = { entries: Object.entries }
s = ''
for (const [k, v] of alias.entries(o)) s += k
const fake = { entries: (x) => [['q', x.a]] }
for (const [k, v] of fake.entries(o)) s += k + v
for (const [k, v] of Object.entries([10, 20])) s += k + v
const g = { p: 1, get q() { return 'g' } }
for (const [k, v] of Object.entries(g)) s += k + v
for (const [k, v] of Object.entries({ z: 1, 1: 'one' })) s += k + v
for (const [k, v] of Object.entries('hi')) s += k + v
out.push(s)
try {
  for (const [k] of Object.entries(null)) out.push(k)
} catch (e) {
  out.push(e.constructor.name)
}

// A generator that yields inside the loop.
function* gen(x) {
  for (const [k, v] of Object.entries(x)) yield k + v
}
out.push([...gen(o)].join(','))
const it = gen(o)
it.next()
out.push(JSON.stringify(it.return(7)))

// A replaced Object.entries is called.
const saved = Object.entries
Object.entries = (x) => [['r', 1]]
s = ''
for (const [k, v] of Object.entries(o)) s += k + v
Object.entries = saved
for (const [k, v] of Object.entries(o)) s += k + v
out.push(s)

// A finished loop's storage serves the next one: nested loops, a break,
// a smaller then a larger object, and a generator parked mid loop while
// other loops finish.
const big = {}
for (let i = 0; i < 40; i++) big['b' + i] = i
s = ''
for (const [k, v] of Object.entries({ p: 1, q: 2 })) {
  for (const [k2, v2] of Object.entries({ x: v, y: v * 10 })) s += k2 + v2
  s += k + v + ';'
}
for (const [k, v] of Object.entries(big)) if (v > 2) break; else s += k
for (const [k, v] of Object.entries({ m: 7 })) s += k + v
let sum = 0
for (const [k, v] of Object.entries(big)) sum += v
s += sum
const park = (function* () { for (const [k, v] of Object.entries(big)) yield k + v })()
s += park.next().value
for (const [k, v] of Object.entries(big)) sum -= v
for (const [k, v] of Object.entries({ z: 9 })) s += k + v
s += park.next().value + park.next().value + sum
out.push(s)

// Patching the array walk mid loop makes the later pairs unpack through
// it.
s = ''
for (const [k, v] of Object.entries(o)) {
  s += k + v
  Array.prototype[Symbol.iterator] = function* () { yield 'X' + this[0]; yield this[1] }
}
out.push(s)
console.log(out.join(' | '))
