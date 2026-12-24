// Map and Set cursors across clear, compaction and their own end: entries
// added after a clear are visited, a cursor survives any run of deletes, and
// an iterator that reported its end stays done.
const out = []
const m = new Map([[1, 1], [2, 2], [3, 3]])
for (const [k] of m) {
  out.push(k)
  if (k === 2) {
    m.clear()
    m.set(7, 7)
    m.set(8, 8)
  }
}

const s = new Set([1, 2, 3, 4])
const it = s.values()
it.next()
it.next()
s.clear()
s.add(9)
out.push('clear', it.next().value, it.next().done)
s.add(10)
out.push(it.next().done, [...it].length)

const drained = s.values()
out.push([...drained].length)
s.add(11)
out.push(drained.next().done)

const f = new Set([1, 2])
f.forEach((x) => {
  out.push('each', x)
  if (x === 1) {
    f.clear()
    f.add(5)
  }
})

const big = new Map()
for (let i = 0; i < 200; i++) big.set(i, i)
const seen = []
for (const [k] of big) {
  seen.push(k)
  if (k === 10) for (let i = 0; i < 200; i++) if (i % 50 !== 49) big.delete(i)
  if (k === 99) for (let i = 200; i < 203; i++) big.set(i, i)
  if (k === 149) big.set(10, 'again')
}
out.push('compact', seen.join())

const queue = new Set([0])
let steps = 0
for (const x of queue) {
  steps++
  if (x < 500) queue.add(x + 1)
  queue.delete(x)
}
out.push('queue', steps, queue.size)
return out
