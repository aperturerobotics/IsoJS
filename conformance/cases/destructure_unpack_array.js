// Array patterns of plain names bound from arrays, which the VM unpacks
// straight onto the stack, and from every value that takes the iterator
// walk instead.
const out = []
const m = new Map([['a', 1], ['b', 2], ['c', 3]])
for (const [k, v] of m) out.push(k + v)
for (const [k, v] of Object.entries({ x: 1, y: 2 })) out.push(k + v)
for (let [k, , v] of [[1, 2, 3], [4], [5, 6, 7, 8]]) out.push(String(k) + v)
const [a, b, c, d] = [1, 2]
out.push([a, b, c, d].join('|'))
const [e] = []
out.push(String(e))
const sparse = []
sparse[0] = 'p'
sparse[100000] = 'q'
const [s0, s1] = sparse
out.push(s0 + s1)
const [h0, h1, h2] = 'hi'
out.push(h0 + h1 + h2)
const [i0, i1] = m.keys()
out.push(i0 + i1)

// A user iterable steps one name at a time, so its next sees the names
// bound before it.
let steps = 0
const iterable = {
  [Symbol.iterator]() {
    return {
      next() {
        steps++
        return { value: steps, done: steps > 3 }
      },
      return() {
        out.push('closed at ' + steps)
        return {}
      },
    }
  },
}
const [u0, u1] = iterable
out.push(u0 + u1)

// An array with its own iterator walks its own way.
const own = [1, 2, 3]
own[Symbol.iterator] = function* () {
  yield 'own'
  yield 'iter'
}
const [o0, o1] = own
out.push(o0 + o1)

// A non iterable throws as before.
try {
  const [z] = 5
  out.push(z)
} catch (err) {
  out.push(err instanceof TypeError)
}

// The same pattern site takes both paths.
function first2(x) {
  const [f, g] = x
  return f + '/' + g
}
out.push(first2([1, 2]), first2('ab'), first2(new Set([3, 4])), first2([5]))

// A patched array iterator is honored at the same site afterwards.
const orig = Array.prototype[Symbol.iterator]
Array.prototype[Symbol.iterator] = function* () {
  yield 'patched'
}
out.push(first2([1, 2]))
for (const [k, v] of [[1, 2]]) out.push(k + '' + v)
Array.prototype[Symbol.iterator] = orig
out.push(first2([1, 2]))

// Captured names bind through cells.
const fns = []
for (const [k, v] of [['x', 1], ['y', 2]]) fns.push(() => k + v)
out.push(fns.map((fn) => fn()).join(','))

// A patched built-in next is honored too.
const arrIterProto = Object.getPrototypeOf([][Symbol.iterator]())
const origNext = arrIterProto.next
let nexts = 0
arrIterProto.next = function () {
  nexts++
  return origNext.call(this)
}
out.push(first2([7, 8]), nexts)
arrIterProto.next = origNext
out.push(first2([9, 10]), nexts)
console.log(out.join(' '))
