// A for of loop that unpacks each Map or Set entry into plain names takes
// the key and value straight from the entry on every step after the first.
const out = []
const m = new Map()
for (let i = 0; i < 40; i++) m.set('k' + i, i)
let sum = 0
for (const [k, v] of m) sum += v + k.length
out.push(sum)
let firsts = ''
for (const [k] of m) firsts += k.length
out.push(firsts.length)
let extra = 0
for (const [k, v, w, x] of m) extra += (w === undefined) + (x === undefined) + v * 0
out.push(extra)
for (const [, v] of new Map([[1, 'a'], [2, 'b'], [3, 'c']])) out.push(v)
const s = new Set(['x', 'y', 'z'])
for (const [a, b] of s.entries()) out.push(a + b)
for (let [a, b] of m.entries()) {
  if (b > 2) break
  a = a + '!'
  out.push(a)
}

// Entries added and deleted while the loop runs are seen and skipped.
const grow = new Map([[0, 0]])
const seen = []
for (const [k, v] of grow) {
  seen.push(k + ':' + v)
  if (k < 5) grow.set(k + 1, v + 10)
  if (k === 2) grow.delete(4)
}
out.push(seen.join(','))

// Captured names get a fresh binding per step.
const fns = []
for (const [k, v] of new Map([['p', 1], ['q', 2], ['r', 3]])) fns.push(() => k + v)
out.push(fns.map((fn) => fn()).join(','))

// Patching the array iterator in the middle of a loop reaches the pairs
// made after it, and restoring it goes back.
const orig = Array.prototype[Symbol.iterator]
const mid = []
let step = 0
for (const [k, v] of new Map([[1, 'a'], [2, 'b'], [3, 'c'], [4, 'd']])) {
  mid.push(k + v)
  step++
  if (step === 2) {
    Array.prototype[Symbol.iterator] = function* () {
      yield 'P'
      yield this.length
    }
  }
  if (step === 3) Array.prototype[Symbol.iterator] = orig
}
out.push(mid.join(','))

// A patched next of the built-in array iterator is seen the same way.
const arrIterProto = Object.getPrototypeOf([][Symbol.iterator]())
const origNext = arrIterProto.next
let nexts = 0
const viaNext = []
for (const [k, v] of new Map([[1, 'a'], [2, 'b'], [3, 'c']])) {
  viaNext.push(k + v)
  if (k === 1) {
    arrIterProto.next = function () {
      nexts++
      return origNext.call(this)
    }
  }
}
arrIterProto.next = origNext
out.push(viaNext.join(','), nexts)

console.log(out.join(' '))
